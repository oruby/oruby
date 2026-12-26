require "logger"
require "stringio"

# Always use a deterministic formatter (no live timestamps/PIDs) when asserting output.
DET_FMT = proc { |sev, _dt, prog, msg| "#{sev}|#{prog}|#{msg}\n" }

def make_logger(level: Logger::DEBUG, progname: nil, formatter: DET_FMT)
  io = StringIO.new
  log = Logger.new(io, level: level, progname: progname, formatter: formatter)
  [log, io]
end

# --- Severity constants ---
t("const: DEBUG is 0") { Logger::DEBUG }
t("const: INFO is 1") { Logger::INFO }
t("const: WARN is 2") { Logger::WARN }
t("const: ERROR is 3") { Logger::ERROR }
t("const: FATAL is 4") { Logger::FATAL }
t("const: UNKNOWN is 5") { Logger::UNKNOWN }

# --- level / level= / sev_threshold / sev_threshold= ---
t("level: default is DEBUG") { make_logger[0].level }
t("level=: integer sets level") { l, _ = make_logger; l.level = Logger::WARN; l.level }
t("level=: symbol :info") { l, _ = make_logger; l.level = :info; l.level }
t("level=: symbol :error") { l, _ = make_logger; l.level = :error; l.level }
t("level=: symbol :fatal") { l, _ = make_logger; l.level = :fatal; l.level }
t("level=: symbol :unknown") { l, _ = make_logger; l.level = :unknown; l.level }
t("level=: string uppercase INFO") { l, _ = make_logger; l.level = "INFO"; l.level }
t("level=: string lowercase warn") { l, _ = make_logger; l.level = "warn"; l.level }
t("level=: invalid string raises ArgumentError") { l, _ = make_logger; l.level = "BOGUS" }
t("level=: invalid symbol raises ArgumentError") { l, _ = make_logger; l.level = :bogus }
t("sev_threshold: alias reads and writes level") {
  l, _ = make_logger
  l.sev_threshold = Logger::ERROR
  [l.sev_threshold, l.level]
}
t("new: level keyword symbol") { make_logger(level: :warn)[0].level }

# --- Predicates at each level ---
t("predicates: at DEBUG level") {
  l, _ = make_logger(level: Logger::DEBUG)
  [l.debug?, l.info?, l.warn?, l.error?, l.fatal?]
}
t("predicates: at INFO level") {
  l, _ = make_logger(level: Logger::INFO)
  [l.debug?, l.info?, l.warn?, l.error?, l.fatal?]
}
t("predicates: at WARN level") {
  l, _ = make_logger(level: Logger::WARN)
  [l.debug?, l.info?, l.warn?, l.error?, l.fatal?]
}
t("predicates: at ERROR level") {
  l, _ = make_logger(level: Logger::ERROR)
  [l.debug?, l.info?, l.warn?, l.error?, l.fatal?]
}
t("predicates: at FATAL level") {
  l, _ = make_logger(level: Logger::FATAL)
  [l.debug?, l.info?, l.warn?, l.error?, l.fatal?]
}
t("predicates: at UNKNOWN level") {
  l, _ = make_logger(level: Logger::UNKNOWN)
  [l.debug?, l.info?, l.warn?, l.error?, l.fatal?]
}

# --- Logging methods & filtering ---
t("debug: logs message at DEBUG") { l, io = make_logger; l.debug("hi"); io.string }
t("info: logs message at INFO") { l, io = make_logger; l.info("hi"); io.string }
t("warn: logs message at WARN") { l, io = make_logger; l.warn("hi"); io.string }
t("error: logs message at ERROR") { l, io = make_logger; l.error("hi"); io.string }
t("fatal: logs message at FATAL") { l, io = make_logger; l.fatal("hi"); io.string }
t("unknown: logs message at UNKNOWN") { l, io = make_logger; l.unknown("hi"); io.string }
t("filter: debug suppressed at INFO") { l, io = make_logger(level: :info); l.debug("no"); io.string }
t("filter: info suppressed at WARN") { l, io = make_logger(level: :warn); l.info("no"); io.string }
t("filter: unknown still logged at UNKNOWN") { l, io = make_logger(level: :unknown); l.unknown("yes"); io.string }
t("filter: block not evaluated when suppressed") {
  called = false
  l, _ = make_logger(level: :warn)
  l.debug { called = true; "nope" }
  called
}
t("block: evaluated when above threshold") {
  l, io = make_logger(level: :info)
  l.info { "lazy" }
  io.string
}
t("return: log method returns true when logged") {
  l, _ = make_logger
  l.info("x")
}
t("return: log method returns true when suppressed") {
  l, _ = make_logger(level: :fatal)
  l.debug("x")
}
t("progname: default progname passed to formatter") {
  l, io = make_logger(progname: "myapp")
  l.info("started")
  io.string
}
t("progname: setter updates progname") {
  l, io = make_logger
  l.progname = "svc"
  l.warn("disk")
  io.string
}
t("progname: block form overrides progname") {
  l, io = make_logger(progname: "default")
  l.info("override") { "msg" }
  io.string
}
t("add: explicit severity and message") {
  l, io = make_logger
  l.add(Logger::WARN, "careful", "mod")
  io.string
}
t("add: nil severity treated as UNKNOWN") {
  l, io = make_logger
  l.add(nil, "mystery")
  io.string
}
t("add: with block") {
  l, io = make_logger
  l.add(Logger::ERROR, nil, "p") { "boom" }
  io.string
}
t("log: alias for add") {
  l, io = make_logger
  l.log(Logger::INFO, "via_log")
  io.string
}
t("<<: writes raw message bypassing formatter and level") {
  l, io = make_logger(level: :fatal)
  l << "raw!\n"
  io.string
}

# --- Message types & formatter ---
t("msg: integer logged via formatter") { l, io = make_logger; l.info(42); io.string }
t("msg: array logged via formatter") { l, io = make_logger; l.info([1, 2]); io.string }
t("msg: exception logged via formatter") {
  l, io = make_logger
  l.error(RuntimeError.new("oops"))
  io.string.include?("oops")
}
t("msg: nil logged via formatter") { l, io = make_logger; l.info(nil); io.string }
t("formatter: receives Time object") {
  got = nil
  l, _ = make_logger(formatter: proc { |_s, dt, _p, _m| got = dt.class; "" })
  l.info("x")
  got
}
t("formatter: nil restores default formatter") {
  l, io = make_logger
  l.formatter = nil
  l.info("hello")
  [io.string.include?("INFO"), io.string.include?("hello")]
}
t("formatter: default Logger::Formatter with fixed time") {
  f = Logger::Formatter.new
  s = f.call("INFO", Time.utc(2025, 1, 2, 3, 4, 5), "app", "msg")
  s.gsub(/#\d+/, "#PID")
}
t("formatter: default Logger::Formatter handles Exception") {
  f = Logger::Formatter.new
  s = f.call("ERROR", Time.utc(2025, 1, 2, 3, 4, 5), "app", RuntimeError.new("boom"))
  [s.include?("RuntimeError"), s.include?("boom")]
}
t("formatter: default Logger::Formatter handles Array inspect") {
  f = Logger::Formatter.new
  s = f.call("DEBUG", Time.utc(2025, 1, 2, 3, 4, 5), "p", [1, 2])
  s.include?("[1, 2]")
}
t("datetime_format: getter and setter") {
  l, _ = make_logger
  l.datetime_format = "%Y-%m-%d"
  l.datetime_format
}
t("datetime_format: applied by default formatter") {
  l, io = make_logger(formatter: nil)
  l.datetime_format = "%Y/%m/%d"
  l.info("check")
  /\d{4}\/\d{2}\/\d{2}/.match?(io.string)
}

# --- Null logger / reopen / close ---
t("new: nil logdev discards messages safely") {
  l = Logger.new(nil)
  [l.info("dropped"), l.error("dropped")]
}
t("reopen: switches output device") {
  l, io1 = make_logger
  io2 = StringIO.new
  l.info("one")
  l.reopen(io2)
  l.info("two")
  [io1.string, io2.string]
}
t("close: closes underlying StringIO") {
  l, io = make_logger
  l.close
  io.closed?
}
t("chain: multiple levels with deterministic formatter") {
  l, io = make_logger(level: :info, progname: "srv")
  l.debug("skip")
  l.info("start")
  l.warn("slow")
  l.error("fail")
  io.string
}
