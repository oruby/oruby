//go:build darwin || linux || freebsd

package io

import (
	"context"
	"errors"
	"math"
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	rt "github.com/oruby/oruby/rt"
	"golang.org/x/sys/unix"
)

func init() { platformInit = initSelect }

func initSelect(mrb *rt.MrbState, cIO rt.RClass) {
	mrb.KernelModule().DefineModuleFunction("select", func(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
		var argv [4]interface{}
		args := mrb.GetArgs().Slice()
		for i, arg := range args {
			argv[i] = arg
		}
		value, err := rt.Funcall(mrb, cIO.Value(), "select", argv[:len(args)]...)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return value
	}, mrb.ArgsArg(1, 3))
	cIO.DefineClassMethod("__poll", ioPoll, mrb.ArgsReq(4))
	cIO.DefineMethod("__oruby_wait_one", ioWaitOne, mrb.ArgsReq(2))
	cIO.DefineMethod("__read_nonblock", ioReadNonblock, mrb.ArgsReq(1))
	cIO.DefineMethod("__write_nonblock", ioWriteNonblock, mrb.ArgsReq(1))
	cIO.DefineMethod("__nonblock", ioNonblock, mrb.ArgsReq(1))
	cIO.DefineMethod("__nonblock?", ioIsNonblock, mrb.ArgsNone())
	cIO.DefineMethod("__reader_gone?", ioReaderGone, mrb.ArgsNone())
	cIO.DefineMethod("__oruby_ioctl", ioIoctl, mrb.ArgsReq(2))
}

// __oruby_ioctl(cmd, arg): ioctl(2) with an Integer argument (result) or a
// String buffer (at least 256 bytes for the call, [result, bytes] back)
func ioIoctl(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	fd, ok := fdOf(mrb, self)
	if !ok {
		return RaiseIOError(mrb, "closed stream")
	}
	a := mrb.GetArgs().Slice()
	cmd := uintptr(a[0].Int64())
	if a[1].Type() == rt.MrbTTString {
		data := a[1].Bytes()
		buf := make([]byte, max(len(data), 256))
		copy(buf, data)
		r, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), cmd, uintptr(unsafe.Pointer(&buf[0])))
		if e != 0 {
			return mrb.SysFail(e)
		}
		return mrb.Value([]interface{}{int(r), binaryStringValue(mrb, buf[:len(data)])})
	}
	r, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), cmd, uintptr(a[1].Int64()))
	if e != 0 {
		return mrb.SysFail(e)
	}
	return rt.Int(int(int(r)))
}

func fdOf(mrb *rt.MrbState, self rt.Value) (int, bool) {
	if f, ok := mrb.Data(self).(*os.File); ok && f != nil {
		fd := RawFd(f)
		return fd, fd >= 0
	}
	if f, ok := mrb.Data(self).(interface{ Fd() uintptr }); ok {
		return int(f.Fd()), true
	}
	return -1, false
}

// PollWakeFD returns a descriptor that becomes readable when the current Ruby
// thread is interrupted or its context is canceled. Finish gives the pipe
// back and reports whether it consumed a wake notification, even if an application
// descriptor was ready at the same time.
func PollWakeFD(mrb *rt.MrbState, ctx context.Context) (fd int, finish func() bool) {
	p, ok := takeWakePipe()
	if !ok {
		return -1, nil
	}
	wake := mrb.SignalWake()
	stop, closed := make(chan struct{}), make(chan bool, 1)
	go func() {
		interrupted := true
		select {
		case <-wake:
		case <-ctx.Done():
		case <-stop:
			interrupted = false
		}
		if interrupted {
			_, _ = syscall.Write(p.w, []byte{0})
		}
		closed <- interrupted
	}()
	return p.r, func() bool {
		close(stop)
		interrupted := <-closed
		if interrupted {
			var b [1]byte
			_, _ = syscall.Read(p.r, b[:])
		}
		p.put()
		return interrupted
	}
}

// wakePipe is a pipe a wait for descriptors watches too; every wait takes one,
// so they are kept: making one costs more than the wait itself. They are plain
// descriptors, as an *os.File would register with the runtime's poller.
type wakePipe struct{ r, w int }

var wakePipes = make(chan wakePipe, 32)

func takeWakePipe() (wakePipe, bool) {
	select {
	case p := <-wakePipes:
		return p, true
	default:
	}
	var fds [2]int
	syscall.ForkLock.RLock()
	err := syscall.Pipe(fds[:])
	if err == nil {
		syscall.CloseOnExec(fds[0])
		syscall.CloseOnExec(fds[1])
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return wakePipe{}, false
	}
	// neither end may block: the byte is a hint
	_ = syscall.SetNonblock(fds[0], true)
	_ = syscall.SetNonblock(fds[1], true)
	return wakePipe{fds[0], fds[1]}, true
}

func (p wakePipe) put() {
	select {
	case wakePipes <- p:
	default:
		_ = syscall.Close(p.r)
		_ = syscall.Close(p.w)
	}
}

// waitStdin waits until reading os.Stdin does not block; the error is what
// a signal's handler or a Timeout deadline raised.
func waitStdin(mrb *rt.MrbState, ctx context.Context) error {
	fds := []unix.PollFd{{Fd: int32(os.Stdin.Fd()), Events: unix.POLLIN}}
	for {
		if n, err := waitReady(fds, 0); n > 0 || err != nil && !errors.Is(err, syscall.EINTR) {
			return nil // ready, or the read tells what is wrong
		}
		fd, finish := PollWakeFD(mrb, ctx)
		if fd < 0 {
			return nil
		}
		mrb.Blocking(func() {
			_, _ = waitReady([]unix.PollFd{fds[0], {Fd: int32(fd), Events: unix.POLLIN}}, int(time.Hour/time.Millisecond))
		})
		if finish() {
			if err := interrupted(mrb, ctx); err != nil {
				return err
			}
		}
	}
}

// __poll(read_fds, write_fds, err_fds, timeout_ms) -> [ready_r_idx, ready_w_idx, ready_e_idx] or nil
//
// A descriptor in more than one list is one poll entry (Darwin's poll
// misses events of a descriptor listed twice). A wake pipe lets a Ruby
// interrupt end the wait. Polling still rechecks descriptors closed concurrently.
func ioPoll(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
	a := mrb.GetArgs().Slice()
	var fds []unix.PollFd
	slot := map[int32]int{}
	type ref struct{ kind, idx, slot int }
	var refs []ref
	for kind := 0; kind < 3; kind++ {
		if a[kind].IsNil() {
			continue
		}
		for i, v := range rt.RArraySlice(a[kind]) {
			ev := int16(unix.POLLIN)
			if kind == 1 {
				ev = unix.POLLOUT
			} else if kind == 2 {
				ev = unix.POLLPRI
			}
			fd := int32(v.Int64())
			j, ok := slot[fd]
			if !ok {
				j = len(fds)
				slot[fd] = j
				fds = append(fds, unix.PollFd{Fd: fd})
			}
			fds[j].Events |= ev
			refs = append(refs, ref{kind, i, j})
		}
	}
	if ready, exc := pollFor(mrb, fds, int(a[3].Int64())); exc != nil {
		return exc
	} else if !ready {
		return mrb.NilValue()
	}
	res := [3][]int{{}, {}, {}}
	for _, r := range refs {
		fd := fds[r.slot]
		if fd.Revents&unix.POLLNVAL != 0 {
			return mrb.Raise(mrb.ClassGet("IOError"), "closed stream")
		}
		want := int16(unix.POLLIN)
		if r.kind == 1 {
			want = unix.POLLOUT
		} else if r.kind == 2 {
			want = unix.POLLPRI
		}
		hit := fd.Revents&want != 0
		if r.kind != 2 && fd.Revents&(unix.POLLHUP|unix.POLLERR) != 0 {
			hit = true
		}
		if hit {
			res[r.kind] = append(res[r.kind], r.idx)
		}
	}
	return mrb.Value([]interface{}{res[0], res[1], res[2]})
}

// pollFor waits up to timeout ms (negative: for ever) for the events of fds,
// setting their Revents; false when the time is up, or the exception a
// signal's handler or another thread raised
func pollFor(mrb *rt.MrbState, fds []unix.PollFd, timeout int) (bool, rt.MrbValue) {
	deadline := time.Now().Add(time.Duration(timeout) * time.Millisecond)
	ctx := mrb.GoContext()
	for {
		wait := int(readSlice / time.Millisecond)
		if timeout >= 0 {
			left := int(time.Until(deadline).Milliseconds())
			if left < 0 {
				left = 0
			}
			if left < wait {
				wait = left
			}
		}
		n, err := waitReady(fds, 0)
		wasWoken := false
		if err == nil && n == 0 && wait > 0 {
			fd, finish := PollWakeFD(mrb, ctx)
			pollFDs := fds
			// A high pipe descriptor alone must not force the select(2)
			// path to use poll(2), which has different exception semantics.
			if fd >= 0 && fd < unix.FD_SETSIZE {
				pollFDs = append(fds, unix.PollFd{Fd: int32(fd), Events: unix.POLLIN})
			}
			mrb.Blocking(func() { n, err = waitReady(pollFDs, wait) })
			copy(fds, pollFDs) // the caller's own, when append moved them
			if finish != nil {
				wasWoken = finish()
				if n > 0 && len(pollFDs) > len(fds) && pollFDs[len(fds)].Revents != 0 {
					n--
				}
			}
		}
		if errors.Is(err, syscall.EBADF) {
			return false, mrb.Raise(mrb.ClassGet("IOError"), "closed stream")
		}
		if err != nil && !errors.Is(err, syscall.EINTR) {
			return false, mrb.RaiseError(err)
		}
		if wasWoken || err != nil || n == 0 {
			if err := interrupted(mrb, ctx); err != nil {
				return false, mrb.RaiseError(err)
			}
		}
		if err == nil && n > 0 {
			return true, nil
		}
		if err == nil && timeout >= 0 && !time.Now().Before(deadline) {
			return false, nil
		}
	}
}

// __oruby_wait_one(write, timeout) -> true, false when the time is up: what
// #wait_readable and #wait_writable are for a plain descriptor and a timeout
// that is nil or a number of seconds; nil leaves it to IO.select
func ioWaitOne(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	write, limit := mrb.GetArgs2()
	fd, ok := fdOf(mrb, self)
	ms := -1
	switch {
	case limit.IsNil():
	case limit.IsInteger() && limit.Int64() >= 0 && limit.Int64() < math.MaxInt32/1000:
		ms = int(limit.Int64()) * 1000
	case limit.Type() == rt.MrbTTFloat && limit.Float64() >= 0 && limit.Float64() < math.MaxInt32/1000:
		ms = int(math.Ceil(limit.Float64() * 1000))
	default:
		ok = false
	}
	if !ok {
		return mrb.NilValue()
	}
	fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	if write.Bool() {
		fds[0].Events = unix.POLLOUT
	} else if len(rbufView(mrb, self)) > 0 { // read ahead or pushed back
		return mrb.TrueValue()
	}
	ready, exc := pollFor(mrb, fds, ms)
	if exc != nil {
		return exc
	}
	if fds[0].Revents&unix.POLLNVAL != 0 {
		return mrb.Raise(mrb.ClassGet("IOError"), "closed stream")
	}
	return mrb.BoolValue(ready)
}

// waitReady waits up to ms for the events of fds, setting their Revents:
// select(2) as MRI's IO.select uses it, so the error set means exceptional
// conditions only (Darwin's poll reports POLLPRI for any readable pipe);
// poll when a descriptor is past FD_SETSIZE
func waitReady(fds []unix.PollFd, ms int) (int, error) {
	maxfd := -1
	for _, f := range fds {
		if int(f.Fd) > maxfd {
			maxfd = int(f.Fd)
		}
	}
	if maxfd >= unix.FD_SETSIZE {
		return unix.Poll(fds, ms)
	}
	var rs, ws, es unix.FdSet
	for _, f := range fds {
		if f.Events&unix.POLLIN != 0 {
			rs.Set(int(f.Fd))
		}
		if f.Events&unix.POLLOUT != 0 {
			ws.Set(int(f.Fd))
		}
		if f.Events&unix.POLLPRI != 0 {
			es.Set(int(f.Fd))
		}
	}
	tv := unix.NsecToTimeval(int64(ms) * int64(time.Millisecond))
	n, err := unix.Select(maxfd+1, &rs, &ws, &es, &tv)
	if err != nil || n == 0 {
		return 0, err
	}
	n = 0
	for i := range fds {
		fd := int(fds[i].Fd)
		fds[i].Revents = 0
		if fds[i].Events&unix.POLLIN != 0 && rs.IsSet(fd) {
			fds[i].Revents |= unix.POLLIN
		}
		if fds[i].Events&unix.POLLOUT != 0 && ws.IsSet(fd) {
			fds[i].Revents |= unix.POLLOUT
		}
		if fds[i].Events&unix.POLLPRI != 0 && es.IsSet(fd) {
			fds[i].Revents |= unix.POLLPRI
		}
		if fds[i].Revents != 0 {
			n++
		}
	}
	return n, nil
}

func ioNonblock(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	fd, ok := fdOf(mrb, self)
	if !ok {
		return mrb.NilValue()
	}
	if err := syscall.SetNonblock(fd, mrb.GetArgsFirst().Bool()); err != nil {
		return mrb.SysFail(err)
	}
	return mrb.GetArgsFirst()
}

func ioIsNonblock(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	fd, ok := fdOf(mrb, self)
	if !ok {
		return rt.False
	}
	fl, err := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
	if err != nil {
		return mrb.SysFail(err)
	}
	return mrb.BoolValue(fl&unix.O_NONBLOCK != 0)
}

// ioReaderGone reports whether nothing reads the other end of the IO (a
// pipe whose read end is closed: POLLERR on Linux, POLLHUP on macOS), where
// data MRI would still hold in its write buffer could no longer be written.
func ioReaderGone(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	fd, ok := fdOf(mrb, self)
	if !ok || fd <= 2 {
		return rt.False
	}
	fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLOUT}}
	if n, err := unix.Poll(fds, 0); err != nil || n == 0 {
		return rt.False
	}
	return mrb.BoolValue(fds[0].Revents&(unix.POLLERR|unix.POLLHUP) != 0)
}

func withNonblock(fd int, f func() (int, error)) (int, error) {
	fl, err := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
	if err != nil {
		return 0, err
	}
	if fl&unix.O_NONBLOCK == 0 {
		if err := syscall.SetNonblock(fd, true); err != nil {
			return 0, err
		}
		// MRI on Linux reads/writes sockets with MSG_DONTWAIT and leaves the
		// mode alone; BSDs and macOS switch the socket to non-blocking for good
		if runtime.GOOS == "linux" || !isSocket(fd) {
			defer syscall.SetNonblock(fd, false)
		}
	}
	for {
		n, err := f()
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		return n, err
	}
}

// RecvNonblock reads what socket self has now into buf: 0 bytes at its end,
// wait when there is nothing yet
func RecvNonblock(mrb *rt.MrbState, self rt.Value, buf []byte) (n int, wait bool, err error) {
	fd, ok := fdOf(mrb, self)
	if !ok {
		return 0, false, syscall.EBADF
	}
	if view := rbufView(mrb, self); len(view) > 0 {
		n = copy(buf, view)
		rbufTake(mrb, self, n)
		return n, false, nil
	}
	n, err = withNonblock(fd, func() (int, error) { return syscall.Read(fd, buf) })
	if errors.Is(err, syscall.EAGAIN) {
		return 0, true, nil
	}
	return max(n, 0), false, err
}

// SendNonblock writes what socket self takes of data now
func SendNonblock(mrb *rt.MrbState, self rt.Value, data []byte) (n int, wait bool, err error) {
	fd, ok := fdOf(mrb, self)
	if !ok {
		return 0, false, syscall.EBADF
	}
	rbufDrop(mrb, self)
	if err := wbufFlush(mrb, self); err != nil {
		return 0, false, mapWriteErr(err)
	}
	n, err = withNonblock(fd, func() (int, error) { return syscall.Write(fd, data) })
	if errors.Is(err, syscall.EAGAIN) {
		return 0, true, nil
	}
	return max(n, 0), false, err
}

// __read_nonblock(maxlen) -> String, :wait_readable or nil at EOF
func ioReadNonblock(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	fd, ok := fdOf(mrb, self)
	if !ok {
		return RaiseIOError(mrb, "closed stream")
	}
	maxlen := int(mrb.GetArgsFirst().Int64())
	// what ungetc pushed back or a read took ahead comes first (MRI)
	if view := rbufView(mrb, self); len(view) > 0 {
		if maxlen > len(view) {
			maxlen = len(view)
		}
		out := append([]byte(nil), view[:maxlen]...)
		rbufTake(mrb, self, maxlen)
		return binaryStringValue(mrb, out)
	}
	buf := make([]byte, maxlen)
	n, err := withNonblock(fd, func() (int, error) { return syscall.Read(fd, buf) })
	if err != nil {
		if errors.Is(err, syscall.EAGAIN) {
			return mrb.SymbolValue(mrb.Intern("wait_readable"))
		}
		return mrb.SysFail(err)
	}
	if n == 0 && len(buf) > 0 {
		return mrb.NilValue()
	}
	return binaryStringValue(mrb, buf[:n])
}

// __write_nonblock(str) -> Integer or :wait_writable
func ioWriteNonblock(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	fd, ok := fdOf(mrb, self)
	if !ok {
		return RaiseIOError(mrb, "closed stream")
	}
	data := mrb.GetArgsFirst().Bytes()
	rbufDrop(mrb, self)
	if err := wbufFlush(mrb, self); err != nil { // as MRI's write_nonblock
		return mrb.RaiseError(mapWriteErr(err))
	}
	n, err := withNonblock(fd, func() (int, error) { return syscall.Write(fd, data) })
	if err != nil {
		if errors.Is(err, syscall.EAGAIN) {
			return mrb.SymbolValue(mrb.Intern("wait_writable"))
		}
		return mrb.SysFail(err)
	}
	return rt.Int(int(n))
}

// isSocket reports whether fd is a socket; read_nonblock leaves sockets (not on Linux) in
// non-blocking mode like Ruby (they are polled), other fds are restored so
// blocking os.File reads keep working.
func isSocket(fd int) bool {
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return false
	}
	return st.Mode&syscall.S_IFMT == syscall.S_IFSOCK
}
