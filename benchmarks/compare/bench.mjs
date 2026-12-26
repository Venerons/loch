// The same programs as bench.loch, for Node.js and Bun:
//   node bench.mjs NAME SIZE TIMES

function fib(n) {
  if (n < 2) return n;
  return fib(n - 1) + fib(n - 2);
}

function loop(n) {
  let total = 0;
  for (let i = 0; i < n; i++) total = (total * 31 + i) % 1000003;
  return total;
}

function mandelbrot(n) {
  let inside = 0;
  for (let row = 0; row < n; row++) {
    const b = 2 * row / n - 1;
    for (let column = 0; column < n; column++) {
      const a = 3 * column / n - 2;
      let x = 0, y = 0;
      let steps = 0;
      while (steps < 50 && x * x + y * y <= 4) {
        const next = x * x - y * y + a;
        y = 2 * x * y + b;
        x = next;
        steps++;
      }
      if (steps === 50) inside++;
    }
  }
  return inside;
}

class Body {
  constructor(x, y, z, vx, vy, vz, mass) {
    this.x = x;
    this.y = y;
    this.z = z;
    this.vx = vx;
    this.vy = vy;
    this.vz = vz;
    this.mass = mass;
  }
}

function energy(bodies) {
  let total = 0;
  for (let i = 0; i < bodies.length; i++) {
    const a = bodies[i];
    total += 0.5 * a.mass * (a.vx * a.vx + a.vy * a.vy + a.vz * a.vz);
    for (let j = i + 1; j < bodies.length; j++) {
      const b = bodies[j];
      const dx = a.x - b.x, dy = a.y - b.y, dz = a.z - b.z;
      total -= a.mass * b.mass / Math.sqrt(dx * dx + dy * dy + dz * dz);
    }
  }
  return total;
}

function nbody(n) {
  const bodies = [
    new Body(0, 0, 0, 0, 0, 0, 40),
    new Body(5, 1, 0.1, 0.5, 2.5, 0, 0.04),
    new Body(8, -4, 0.3, 1, 1.8, 0.1, 0.01),
    new Body(-13, 15, 0.2, -1, -0.9, 0, 0.002),
    new Body(15, -26, 0.2, 1, 0.6, -0.1, 0.002),
  ];
  const dt = 0.01;
  for (let step = 0; step < n; step++) {
    for (let i = 0; i < bodies.length; i++) {
      const a = bodies[i];
      for (let j = i + 1; j < bodies.length; j++) {
        const b = bodies[j];
        const dx = a.x - b.x;
        const dy = a.y - b.y;
        const dz = a.z - b.z;
        const squared = dx * dx + dy * dy + dz * dz;
        const force = dt / (squared * Math.sqrt(squared));
        a.vx -= dx * b.mass * force;
        a.vy -= dy * b.mass * force;
        a.vz -= dz * b.mass * force;
        b.vx += dx * a.mass * force;
        b.vy += dy * a.mass * force;
        b.vz += dz * a.mass * force;
      }
    }
    for (const b of bodies) {
      b.x += dt * b.vx;
      b.y += dt * b.vy;
      b.z += dt * b.vz;
    }
  }
  return Math.floor(energy(bodies) * 1000000);
}

function sieve(n) {
  const composite = [];
  for (let i = 0; i < n; i++) composite.push(false);
  let count = 0;
  for (let i = 2; i < n; i++) {
    if (!composite[i]) {
      count++;
      for (let j = i * i; j < n; j += i) composite[j] = true;
    }
  }
  return count;
}

function newMatrix(n, seed) {
  const rows = [];
  for (let i = 0; i < n; i++) {
    const row = [];
    for (let j = 0; j < n; j++) row.push((i * seed + j) % 10);
    rows.push(row);
  }
  return rows;
}

function matrix(n) {
  const a = newMatrix(n, 3);
  const b = newMatrix(n, 7);
  let trace = 0;
  for (let i = 0; i < n; i++) {
    const row = a[i];
    const result = [];
    for (let j = 0; j < n; j++) {
      let sum = 0;
      for (let k = 0; k < n; k++) sum += row[k] * b[k][j];
      result.push(sum);
    }
    trace += result[i];
  }
  return trace;
}

class Node {
  constructor(left, right) {
    this.left = left;
    this.right = right;
  }

  size() {
    if (this.left === null || this.right === null) return 1;
    return 1 + this.left.size() + this.right.size();
  }
}

function newTree(depth) {
  if (depth === 0) return new Node(null, null);
  return new Node(newTree(depth - 1), newTree(depth - 1));
}

function trees(n) {
  let total = 0;
  for (let i = 0; i < n; i++) total += newTree(12).size();
  return total;
}

function maps(n) {
  const counts = new Map();
  let x = 1;
  for (let i = 0; i < n; i++) {
    x = x * 7919 % 1000003;
    const key = `k${x % 5000}`;
    counts.set(key, (counts.get(key) ?? 0) + 1);
  }
  let total = 0;
  for (const [key, count] of counts) total += key.length * count;
  return total;
}

function strings(n) {
  const parts = [];
  for (let i = 0; i < n; i++) parts.push(`item${i % 1000}`);
  const text = parts.join(",").toUpperCase().replaceAll("ITEM1", "x");
  let total = 0;
  for (const part of text.split(",")) {
    if (part.startsWith("x")) total += part.length;
  }
  return total;
}

function sorting(n) {
  const numbers = [], items = [];
  let x = 1;
  for (let i = 0; i < n; i++) {
    x = x * 7919 % 1000003;
    numbers.push(x);
    items.push({ key: x, value: i });
  }
  numbers.sort((a, b) => a - b);
  items.sort((a, b) => a.key - b.key);
  let total = 0;
  for (let i = 0; i < n; i++) total = (total * 31 + numbers[i] + items[i].key) % 1000003;
  return total;
}

function closures(n) {
  const xs = [];
  for (let i = 0; i < n; i++) xs.push(i);
  return xs
    .map((x) => x * 2)
    .filter((x) => x % 3 === 0)
    .reduce((a, b) => a + b, 0);
}

function* numbersTo(n) {
  for (let i = 0; i < n; i++) yield i;
}

function* evens(numbers) {
  for (const i of numbers) {
    if (i % 2 === 0) yield i;
  }
}

function generators(n) {
  let total = 0;
  for (const i of evens(numbersTo(n))) total += i;
  return total;
}

const programs = {
  fib, loop, mandelbrot, nbody, sieve, matrix, trees, maps, strings, sorting, closures, generators,
};
const [name, size, count] = process.argv.slice(2);
const run = programs[name];
let result;
const times = [];
for (let i = 0; i < Number(count); i++) {
  const start = performance.now();
  result = run(Number(size));
  times.push(performance.now() - start);
}
console.log(result, times.join(" "));
