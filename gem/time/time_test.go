//go:build !oruby_pure

package time

import (
	"testing"
	"time"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/gem/assert"
)

func TestTimeStorage(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	// Structs - time.Time
	tt := time.Now()
	tv := mrb.Value(tt)
	assert.Expect(t, tv.Type() == oruby.MrbTTCData, "Expecting Time as DATA mrb value, got MRB_TT %v", mrb.TypeName(tv))
	assert.Expect(t, mrb.ObjClassname(tv) == "Time", "Expecting Time class name, got %v", mrb.ObjClassname(tv))

	tvc := mrb.Intf(tv).(time.Time)

	assert.Equal(t, tvc.Day(), tt.Day())
	assert.Equal(t, tvc.Month(), tt.Month())
	assert.Equal(t, tvc.Year(), tt.Year())
	assert.Equal(t, tvc.Hour(), tt.Hour())
	assert.Equal(t, tvc.Minute(), tt.Minute())
	assert.Equal(t, tvc.Second(), tt.Second())
	assert.Equal(t, tvc.Nanosecond(), tt.Nanosecond())

	tt = time.Now()
	tp := &tt
	tv = mrb.Value(tp)
	tcp := mrb.Intf(tv).(*time.Time)
	assert.Equal(t, tp, tcp)
	assert.Equal(t, tt, *tcp)
}

func TestTimeRb(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	assert.AssertFile(t, mrb, "time_test.rb")
}

func TestSpaceShip(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	assert.AssertCode(t, mrb, `
	assert('Time#<=>', '15.2.19.7.3') do
		t1 = Time.at(1300000000.0)
		t2 = Time.at(1400000000.0)
		t3 = Time.at(1500000000.0)

		assert_equal(1, t2 <=> t1)
		assert_equal(0, t2 <=> t2)
		assert_equal(-1, t2 <=> t3)
		assert_nil(t2 <=> nil)
	end`)
}

func TestGetGM(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	assert.AssertCode(t, mrb, `
	assert('Time#getgm', '15.2.19.7.8') do
		t = Time.at(1300000000.0)
		gm = t.getgm
  		assert_equal("Sun Mar 13 07:06:40 2011", gm.asctime)
  		assert_equal("Sun Mar 13 07:06:40 2011", Time.at(1300000000.0).getgm.asctime); 
	end
	`)
}

func TestToS(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	assert.AssertCode(t, mrb, `
	assert('Time#to_s') do
		assert_equal("2003-04-05 06:07:08 UTC", Time.gm(2003,4,5,6,7,8,9).to_s)
	end
	`)
}

func TestIsTimeDST(t *testing.T) {
	dst := time.Date(2012, time.December, 23, 0, 0, 0, 0, time.UTC)
	assert.Expect(t, !isDST(dst), "%v should not be dst", dst)

	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip("no tzdata:", err)
	}
	dst = time.Date(2012, time.July, 23, 0, 0, 0, 0, loc)
	assert.Expect(t, isDST(dst), "%v should be dst", dst)
}

func TestTimeSubclass(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	assert.AssertCode(t, mrb, `
	assert('Time subclass constructors') do
		class MyTime < Time
			def tag; :ok; end
		end
		assert_equal(MyTime, MyTime.at(1000).class)
		assert_equal(:ok, MyTime.at(1000).tag)
		assert_equal(MyTime, MyTime.at(1000.5).class)
		assert_equal(MyTime, MyTime.at(Time.at(1000)).class)
		assert_equal(MyTime, MyTime.now.class)
		assert_equal(MyTime, MyTime.utc(2020, 1, 1).class)
		assert_equal(MyTime, MyTime.local(2020, 1, 1).class)
		assert_equal(MyTime, MyTime.at(1000).getutc.class)
		assert_equal(MyTime, MyTime.at(1000).getlocal.class)
		assert_equal(Time, (MyTime.at(1000) + 10).class)
		assert_equal(Time, (MyTime.at(1000) - 10).class)
	end
	`)
}
