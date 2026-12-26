# Module.nesting

p [:top, Module.nesting]

module NestA
  p [:in_a, Module.nesting]

  module ::NestA
    p [:reopen_a, Module.nesting]
  end

  class << self
    p [:sclass, Module.nesting]
    def sm
      Module.nesting
    end
  end

  def self.cm
    Module.nesting
  end

  def self.nested_def
    def self.inner_m
      Module.nesting
    end
    inner_m
  end

  class NestB
    p [:in_b, Module.nesting]

    def self.cm
      Module.nesting
    end

    def im
      Module.nesting
    end

    def blk
      [1].map { Module.nesting }.first
    end

    define_method(:dm) { Module.nesting }
  end
end

class ::Object
  $nest_obj = Module.nesting
end

p [:class_object, $nest_obj]
p [:a_cm, NestA.cm]
p [:a_sm, NestA.sm]
p [:a_nested_def, NestA.nested_def]
p [:b_cm, NestA::NestB.cm]
p [:b_im, NestA::NestB.new.im]
p [:b_blk, NestA::NestB.new.blk]
p [:b_dm, NestA::NestB.new.dm]
p [:class_eval_blk, NestA.class_eval { Module.nesting }]
