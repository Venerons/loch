-- The same programs as bench.loch: lua bench.lua NAME SIZE TIMES
local programs = {}

local function fib(n)
  if n < 2 then return n end
  return fib(n - 1) + fib(n - 2)
end
programs.fib = fib

function programs.loop(n)
  local total = 0
  for i = 0, n - 1 do total = (total * 31 + i) % 1000003 end
  return total
end

function programs.mandelbrot(n)
  local inside = 0
  for row = 0, n - 1 do
    local b = 2.0 * row / n - 1
    for column = 0, n - 1 do
      local a = 3.0 * column / n - 2
      local x, y = 0.0, 0.0
      local steps = 0
      while steps < 50 and x * x + y * y <= 4 do
        local next = x * x - y * y + a
        y = 2 * x * y + b
        x = next
        steps = steps + 1
      end
      if steps == 50 then inside = inside + 1 end
    end
  end
  return inside
end

local function energy(bodies)
  local total = 0.0
  for i, a in ipairs(bodies) do
    total = total + 0.5 * a.mass * (a.vx * a.vx + a.vy * a.vy + a.vz * a.vz)
    for j = i + 1, #bodies do
      local b = bodies[j]
      local dx, dy, dz = a.x - b.x, a.y - b.y, a.z - b.z
      total = total - a.mass * b.mass / math.sqrt(dx * dx + dy * dy + dz * dz)
    end
  end
  return total
end

function programs.nbody(n)
  local bodies = {
    {x = 0.0, y = 0.0, z = 0.0, vx = 0.0, vy = 0.0, vz = 0.0, mass = 40.0},
    {x = 5.0, y = 1.0, z = 0.1, vx = 0.5, vy = 2.5, vz = 0.0, mass = 0.04},
    {x = 8.0, y = -4.0, z = 0.3, vx = 1.0, vy = 1.8, vz = 0.1, mass = 0.01},
    {x = -13.0, y = 15.0, z = 0.2, vx = -1.0, vy = -0.9, vz = 0.0, mass = 0.002},
    {x = 15.0, y = -26.0, z = 0.2, vx = 1.0, vy = 0.6, vz = -0.1, mass = 0.002},
  }
  local sqrt = math.sqrt
  local dt = 0.01
  for _ = 1, n do
    for i = 1, #bodies do
      local a = bodies[i]
      for j = i + 1, #bodies do
        local b = bodies[j]
        local dx = a.x - b.x
        local dy = a.y - b.y
        local dz = a.z - b.z
        local squared = dx * dx + dy * dy + dz * dz
        local force = dt / (squared * sqrt(squared))
        a.vx = a.vx - dx * b.mass * force
        a.vy = a.vy - dy * b.mass * force
        a.vz = a.vz - dz * b.mass * force
        b.vx = b.vx + dx * a.mass * force
        b.vy = b.vy + dy * a.mass * force
        b.vz = b.vz + dz * a.mass * force
      end
    end
    for _, b in ipairs(bodies) do
      b.x = b.x + dt * b.vx
      b.y = b.y + dt * b.vy
      b.z = b.z + dt * b.vz
    end
  end
  return math.floor(energy(bodies) * 1000000)
end

function programs.sieve(n)
  local composite = {}
  for i = 1, n do composite[i] = false end
  local count = 0
  for i = 2, n - 1 do
    if not composite[i + 1] then
      count = count + 1
      for j = i * i, n - 1, i do composite[j + 1] = true end
    end
  end
  return count
end

local function new_matrix(n, seed)
  local rows = {}
  for i = 0, n - 1 do
    local row = {}
    for j = 0, n - 1 do row[j + 1] = (i * seed + j) % 10 + 0.0 end
    rows[i + 1] = row
  end
  return rows
end

function programs.matrix(n)
  local a = new_matrix(n, 3)
  local b = new_matrix(n, 7)
  local trace = 0.0
  for i = 1, n do
    local row = a[i]
    local result = {}
    for j = 1, n do
      local sum = 0.0
      for k = 1, n do sum = sum + row[k] * b[k][j] end
      result[j] = sum
    end
    trace = trace + result[i]
  end
  return math.floor(trace)
end

local Node = {}
Node.__index = Node

local function new_tree(depth)
  if depth == 0 then return setmetatable({}, Node) end
  return setmetatable({left = new_tree(depth - 1), right = new_tree(depth - 1)}, Node)
end

function Node:size()
  local left, right = self.left, self.right
  if left == nil or right == nil then return 1 end
  return 1 + left:size() + right:size()
end

function programs.trees(n)
  local total = 0
  for _ = 1, n do total = total + new_tree(12):size() end
  return total
end

function programs.maps(n)
  local counts = {}
  local x = 1
  for _ = 1, n do
    x = x * 7919 % 1000003
    local key = "k" .. x % 5000
    counts[key] = (counts[key] or 0) + 1
  end
  local total = 0
  for key, count in pairs(counts) do total = total + #key * count end
  return total
end

function programs.strings(n)
  local parts = {}
  for i = 0, n - 1 do parts[#parts + 1] = "item" .. i % 1000 end
  local text = table.concat(parts, ","):upper():gsub("ITEM1", "x")
  local total = 0
  for part in text:gmatch("[^,]+") do
    if part:sub(1, 1) == "x" then total = total + #part end
  end
  return total
end

function programs.sorting(n)
  local numbers, items = {}, {}
  local x = 1
  for i = 1, n do
    x = x * 7919 % 1000003
    numbers[i] = x
    items[i] = {key = x, value = i - 1}
  end
  table.sort(numbers)
  table.sort(items, function(a, b) return a.key < b.key end)
  local total = 0
  for i = 1, n do total = (total * 31 + numbers[i] + items[i].key) % 1000003 end
  return total
end

-- Lua has no such functions in its library.
local function map(xs, change)
  local result = {}
  for i = 1, #xs do result[i] = change(xs[i]) end
  return result
end

local function filter(xs, test)
  local result = {}
  for i = 1, #xs do
    local x = xs[i]
    if test(x) then result[#result + 1] = x end
  end
  return result
end

local function reduce(xs, start, combine)
  for i = 1, #xs do start = combine(start, xs[i]) end
  return start
end

function programs.closures(n)
  local xs = {}
  for i = 0, n - 1 do xs[#xs + 1] = i end
  local doubled = map(xs, function(x) return x * 2 end)
  local filtered = filter(doubled, function(x) return x % 3 == 0 end)
  return reduce(filtered, 0, function(a, b) return a + b end)
end

local function numbers_to(n)
  return coroutine.wrap(function()
    for i = 0, n - 1 do coroutine.yield(i) end
  end)
end

local function evens(numbers)
  return coroutine.wrap(function()
    for i in numbers do
      if i % 2 == 0 then coroutine.yield(i) end
    end
  end)
end

function programs.generators(n)
  local total = 0
  for i in evens(numbers_to(n)) do total = total + i end
  return total
end

-- os.clock is the time of the processor, which is the same here: Lua has only
-- one thread, and never waits. The standard library has no finer clock.
local run, size = programs[arg[1]], math.tointeger(tonumber(arg[2]))
local result
local times = {}
for i = 1, tonumber(arg[3]) do
  local start = os.clock()
  result = run(size)
  times[i] = (os.clock() - start) * 1000
end
print(result, table.concat(times, " "))
