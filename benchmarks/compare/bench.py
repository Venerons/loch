# The same programs as bench.loch: python3 bench.py NAME SIZE TIMES
import math
import sys
import time
from functools import reduce


def fib(n):
    if n < 2:
        return n
    return fib(n - 1) + fib(n - 2)


def loop(n):
    total = 0
    for i in range(n):
        total = (total * 31 + i) % 1000003
    return total


def mandelbrot(n):
    inside = 0
    for row in range(n):
        b = 2.0 * row / n - 1
        for column in range(n):
            a = 3.0 * column / n - 2
            x = y = 0.0
            steps = 0
            while steps < 50 and x * x + y * y <= 4:
                next = x * x - y * y + a
                y = 2 * x * y + b
                x = next
                steps += 1
            if steps == 50:
                inside += 1
    return inside


class Body:
    __slots__ = ("x", "y", "z", "vx", "vy", "vz", "mass")

    def __init__(self, x, y, z, vx, vy, vz, mass):
        self.x = x
        self.y = y
        self.z = z
        self.vx = vx
        self.vy = vy
        self.vz = vz
        self.mass = mass


def energy(bodies):
    total = 0.0
    for i, a in enumerate(bodies):
        total += 0.5 * a.mass * (a.vx * a.vx + a.vy * a.vy + a.vz * a.vz)
        for j in range(i + 1, len(bodies)):
            b = bodies[j]
            dx = a.x - b.x
            dy = a.y - b.y
            dz = a.z - b.z
            total -= a.mass * b.mass / math.sqrt(dx * dx + dy * dy + dz * dz)
    return total


def nbody(n):
    bodies = [
        Body(0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 40.0),
        Body(5.0, 1.0, 0.1, 0.5, 2.5, 0.0, 0.04),
        Body(8.0, -4.0, 0.3, 1.0, 1.8, 0.1, 0.01),
        Body(-13.0, 15.0, 0.2, -1.0, -0.9, 0.0, 0.002),
        Body(15.0, -26.0, 0.2, 1.0, 0.6, -0.1, 0.002),
    ]
    sqrt = math.sqrt
    dt = 0.01
    for _ in range(n):
        for i in range(len(bodies)):
            a = bodies[i]
            for j in range(i + 1, len(bodies)):
                b = bodies[j]
                dx = a.x - b.x
                dy = a.y - b.y
                dz = a.z - b.z
                squared = dx * dx + dy * dy + dz * dz
                force = dt / (squared * sqrt(squared))
                a.vx -= dx * b.mass * force
                a.vy -= dy * b.mass * force
                a.vz -= dz * b.mass * force
                b.vx += dx * a.mass * force
                b.vy += dy * a.mass * force
                b.vz += dz * a.mass * force
        for b in bodies:
            b.x += dt * b.vx
            b.y += dt * b.vy
            b.z += dt * b.vz
    return math.floor(energy(bodies) * 1000000)


def sieve(n):
    composite = []
    for i in range(n):
        composite.append(False)
    count = 0
    for i in range(2, n):
        if not composite[i]:
            count += 1
            for j in range(i * i, n, i):
                composite[j] = True
    return count


def new_matrix(n, seed):
    rows = []
    for i in range(n):
        row = []
        for j in range(n):
            row.append(float((i * seed + j) % 10))
        rows.append(row)
    return rows


def matrix(n):
    a = new_matrix(n, 3)
    b = new_matrix(n, 7)
    trace = 0.0
    for i in range(n):
        row = a[i]
        result = []
        for j in range(n):
            sum = 0.0
            for k in range(n):
                sum += row[k] * b[k][j]
            result.append(sum)
        trace += result[i]
    return int(trace)


class Node:
    __slots__ = ("left", "right")

    def __init__(self, left, right):
        self.left = left
        self.right = right

    def size(self):
        left = self.left
        right = self.right
        if left is None or right is None:
            return 1
        return 1 + left.size() + right.size()


def new_tree(depth):
    if depth == 0:
        return Node(None, None)
    return Node(new_tree(depth - 1), new_tree(depth - 1))


def trees(n):
    total = 0
    for _ in range(n):
        total += new_tree(12).size()
    return total


def maps(n):
    counts = {}
    x = 1
    for _ in range(n):
        x = x * 7919 % 1000003
        key = f"k{x % 5000}"
        counts[key] = counts.get(key, 0) + 1
    total = 0
    for key, count in counts.items():
        total += len(key) * count
    return total


def strings(n):
    parts = []
    for i in range(n):
        parts.append(f"item{i % 1000}")
    text = ",".join(parts).upper().replace("ITEM1", "x")
    total = 0
    for part in text.split(","):
        if part.startswith("x"):
            total += len(part)
    return total


class Item:
    __slots__ = ("key", "value")

    def __init__(self, key, value):
        self.key = key
        self.value = value


def sorting(n):
    numbers = []
    items = []
    x = 1
    for i in range(n):
        x = x * 7919 % 1000003
        numbers.append(x)
        items.append(Item(x, i))
    numbers.sort()
    items.sort(key=lambda item: item.key)
    total = 0
    for i in range(n):
        total = (total * 31 + numbers[i] + items[i].key) % 1000003
    return total


def closures(n):
    xs = []
    for i in range(n):
        xs.append(i)
    doubled = list(map(lambda x: x * 2, xs))
    filtered = list(filter(lambda x: x % 3 == 0, doubled))
    return reduce(lambda a, b: a + b, filtered, 0)


def numbers_to(n):
    for i in range(n):
        yield i


def evens(numbers):
    for i in numbers:
        if i % 2 == 0:
            yield i


def generators(n):
    total = 0
    for i in evens(numbers_to(n)):
        total += i
    return total


def main():
    run = globals()[sys.argv[1]]
    size = int(sys.argv[2])
    result = None
    times = []
    for _ in range(int(sys.argv[3])):
        start = time.perf_counter()
        result = run(size)
        times.append((time.perf_counter() - start) * 1000)
    print(result, *times)


main()
