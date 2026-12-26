# Kernel#fork and Process.fork (exists, public :fork works, NotImplementedError & respond_to? false when unimplemented)

p Kernel.private_instance_methods(false).include?(:fork)
p Kernel.public_methods(false).include?(:fork)

class ForkPub
  public :fork
end
p ForkPub.public_instance_methods(false).include?(:fork)
p ForkPub.method_defined?(:fork)

if Process.respond_to?(:fork)
  p [:consistent, Object.new.respond_to?(:fork, true), Kernel.respond_to?(:fork)]
else
  no_resp = !Object.new.respond_to?(:fork) &&
            !Object.new.respond_to?(:fork, true) &&
            !Kernel.respond_to?(:fork) &&
            !Process.respond_to?(:fork, true)
  all_ni = [
    -> { Kernel.fork },
    -> { ForkPub.new.fork },
    -> { Process.fork },
  ].all? do |fn|
    begin
      fn.call
      false
    rescue NotImplementedError
      true
    end
  end
  p [:consistent, no_resp, all_ni]
end
