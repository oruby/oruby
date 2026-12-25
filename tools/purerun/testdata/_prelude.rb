# Put before every case file. t("method: what") { value } prints one line.
$stdout.sync = true
def t(label)
  r = begin
    yield.inspect
  rescue Exception => e
    raise if e.is_a?(SystemExit) || e.is_a?(Interrupt)
    "#{e.class}: #{e.message}"
  end
  # addresses differ from run to run
  r = r.gsub(/0x[0-9a-f]{6,}/, "0xX")
  puts "#{label} => #{r.dump}"
end
