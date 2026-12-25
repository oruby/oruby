# class: MatchData
MD = /(?<a>\w+)-(?<b>\d+)/.match("pre foo-42 post")

t("==: equal") { [MD == MD, MD == /(?<a>\w+)-(?<b>\d+)/.match("pre foo-42 post"), MD == "foo-42"] }
t("[]: index, range, name") { [MD[0], MD[1], MD[2], MD[:b], MD[1, 2], MD[1..2], MD[9]] }
t("begin: basic") { [MD.begin(0), MD.begin(1), MD.begin(:b)] }
t("bytebegin: basic") { [MD.bytebegin(0), MD.bytebegin(1)] }
t("byteend: basic") { [MD.byteend(0), MD.byteend(1)] }
t("byteoffset: basic") { [MD.byteoffset(0), MD.byteoffset(1)] }
t("captures: basic") { MD.captures }
t("deconstruct: basic") { MD.deconstruct }
t("deconstruct_keys: basic") { [MD.deconstruct_keys([:a]), MD.deconstruct_keys(nil)] }
t("end: basic") { [MD.end(0), MD.end(1), MD.end(:b)] }
t("eql?: basic") { [MD.eql?(MD), MD.eql?("x")] }
t("hash: stable") { [MD.hash == MD.hash, MD.hash.is_a?(Integer)] }
t("inspect: basic") { MD.inspect.include?("foo-42") }
t("integer_at: missing check") { MD.respond_to?(:integer_at) }
t("length: basic") { MD.length }
t("match: basic") { [MD.match(0), MD.match(1), MD.match(:b)] }
t("match_length: basic") { [MD.match_length(0), MD.match_length(1), MD.match_length(:b)] }
t("named_captures: basic") { MD.named_captures }
t("names: basic") { MD.names }
t("offset: basic") { [MD.offset(0), MD.offset(1), MD.offset(:b)] }
t("post_match: basic") { MD.post_match }
t("pre_match: basic") { MD.pre_match }
t("regexp: basic") { MD.regexp.source }
t("size: alias") { MD.size }
t("string: frozen copy") { [MD.string, MD.string.frozen?] }
t("to_a: basic") { MD.to_a }
t("to_s: basic") { MD.to_s }
t("values_at: basic") { MD.values_at(0, 2, :a) }
