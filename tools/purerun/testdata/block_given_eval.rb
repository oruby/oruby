def ev(&b) = eval("block_given?")
p ev {}, ev
def ev1 = eval("block_given?")
p ev1 {}, ev1
def ev2(&b) = eval("[1].map { block_given? }")
p ev2 {}, ev2
def ev3(&b) = binding.eval("block_given?")
p ev3 {}, ev3
