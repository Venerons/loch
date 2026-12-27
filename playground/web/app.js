// The page: the editor, the output and the shore between them. The programs are
// executed by the command loch in a Web Worker: see worker.js.
"use strict";

const $ = (id) => document.getElementById(id);
const source = $("source");
const data = JSON.parse($("data").textContent); // {keywords, examples: [{title, code}]}
const file = "main.loch";

// Executing the command.

const worker = {
  code: URL.createObjectURL(new Blob([$("worker").textContent], { type: "text/javascript" })),
  module: null, // the compiled interpreter
  current: null, // the Worker, which can execute many commands, one at a time
  busy: null, // the command being executed: {onMessage, finish}

  async load() {
    const text = $("interpreter").textContent.trim();
    $("interpreter").remove();
    const packed = Uint8Array.from(atob(text), (c) => c.charCodeAt(0));
    const stream = new Blob([packed]).stream().pipeThrough(new DecompressionStream("gzip"));
    this.module = await WebAssembly.compile(await new Response(stream).arrayBuffer());
  },

  // execute runs loch with some arguments, and returns the last message of worker.js,
  // or {type: "stopped"}. The others are for the function onMessage.
  execute(args, onMessage) {
    if (!this.current) {
      this.current = new Worker(this.code);
      this.current.onmessage = ({ data }) => {
        if (data.type === "exit") this.end(data, false);
        else if (data.type === "crash") this.end(data, true);
        else this.busy?.onMessage(data);
      };
      this.current.onerror = (event) => {
        event.preventDefault();
        this.end({ type: "crash", message: event.message }, true);
      };
    }
    return new Promise((resolve) => {
      this.busy = { onMessage, finish: resolve };
      this.current.postMessage({ type: "start", module: this.module, arguments: args, files: { [file]: source.value } });
    });
  },
  send(text) { this.current?.postMessage({ type: "input", text }); },
  stop() { this.end({ type: "stopped" }, true); },

  end(result, terminate) {
    if (terminate) {
      this.current?.terminate();
      this.current = null;
    }
    const busy = this.busy;
    this.busy = null;
    busy?.finish(result);
  },
};

// collect executes a command that ends soon, and returns its result and what it has
// written.
async function collect(...args) {
  const decoder = new TextDecoder();
  let text = "";
  const result = await worker.execute(args, (message) => {
    if (message.type === "output") text += decoder.decode(message.bytes, { stream: true });
  });
  return { ...result, text };
}

// Only one command at a time is executed. Checking and formatting are fast, so the
// others wait for them; while a program is running, instead, they are not available.
let running = false;
let quick = Promise.resolve();
function whenIdle(action) {
  const result = quick.then(() => (running ? undefined : action()));
  quick = result.catch((error) => console.error(error));
  return result;
}

// The output.

const output = {
  pending: [], // what has not been added to the page yet: {kind, text}
  length: 0,
  limit: 400_000, // of the characters in the page: the oldest are removed
  decoders: {},

  clear() {
    this.pending = [];
    this.length = 0;
    this.decoders = {};
    $("output").replaceChildren();
  },
  write(stream, bytes) {
    const decoder = (this.decoders[stream] ??= new TextDecoder());
    this.add(stream === 2 ? "error" : "", decoder.decode(bytes, { stream: true }));
  },
  add(kind, text) {
    if (this.pending.length === 0) requestAnimationFrame(() => this.show());
    const last = this.pending[this.pending.length - 1];
    if (last?.kind === kind) last.text += text;
    else this.pending.push({ kind, text });
  },
  show() {
    const box = $("console");
    const atEnd = box.scrollHeight - box.scrollTop - box.clientHeight < 40;
    for (const { kind, text } of this.pending) {
      const span = document.createElement("span");
      span.className = kind;
      if (kind === "error") span.append(...withLinks(text));
      else span.textContent = text.slice(-this.limit);
      this.length += span.textContent.length;
      $("output").append(span);
    }
    this.pending = [];
    while (this.length > this.limit && $("output").childElementCount > 1) {
      this.length -= $("output").firstChild.textContent.length;
      $("output").firstChild.remove();
    }
    if (atEnd) box.scrollTop = box.scrollHeight;
  },
};

// withLinks turns the positions in the error messages into links to the program.
function withLinks(text) {
  return text.split(/(main\.loch:\d+:\d+)/).map((part, i) => {
    if (i % 2 === 0) return part;
    const [, line, column] = part.split(":").map(Number);
    const link = document.createElement("a");
    link.textContent = `line ${line}, column ${column}`;
    link.tabIndex = 0;
    link.onclick = () => goTo(line, column);
    link.onkeydown = (event) => { if (event.key === "Enter") goTo(line, column); };
    return link;
  });
}

function setStatus(text, alarm = false) {
  $("status").textContent = text;
  $("status").classList.toggle("alarm", alarm);
}

const duration = (ms) => (ms < 1000 ? `${Math.round(ms)} ms` : `${(ms / 1000).toFixed(2)} s`);

async function run() {
  if (running) {
    worker.stop();
    return;
  }
  if (!worker.module) return;
  await quick;
  if (running) return;
  running = true;
  output.clear();
  setProblems([]);
  $("app").classList.add("running");
  $("face").textContent = "Stop";
  $("format").disabled = $("licenses").disabled = true;
  setStatus("Running…");
  shore.move();

  const start = performance.now();
  let written = 0;
  let errors = "";
  const decoder = new TextDecoder();
  const result = await worker.execute(["run", file], (message) => {
    if (message.type === "waiting") {
      setStatus("Waiting for your input");
      $("answer").hidden = false;
      $("line").focus();
      return;
    }
    written += message.bytes.length;
    if (message.stream === 2) errors += decoder.decode(message.bytes, { stream: true });
    output.write(message.stream, message.bytes);
    if (written > 50_000_000) {
      worker.stop();
      output.add("error", "\nStopped: the program writes too much.\n");
    }
  });
  const time = duration(performance.now() - start);

  running = false;
  $("app").classList.remove("running");
  $("face").textContent = "Run";
  $("format").disabled = $("licenses").disabled = false;
  $("answer").hidden = true;
  if (document.activeElement === document.body) source.focus();
  if (result.type === "stopped") {
    setStatus(`Stopped after ${time}`);
  } else if (result.type === "crash") {
    setStatus("The interpreter stopped", true);
    const deep = /call stack|recursion/i.test(result.message);
    output.add("error", deep ? "The calls are nested too deeply for this browser.\n" : result.message + "\n");
  } else if (result.status === 0) {
    setStatus(`Finished in ${time}`);
  } else if (result.status === 2) {
    setProblems(problemsIn(errors));
    setStatus(errors.trim() ? "The program was not run" : `Ended with status 2 in ${time}`, true);
  } else {
    setStatus(`Ended with ${errors.trim() ? "an error" : "status " + result.status} in ${time}`, true);
  }
  if (changed) check();
}

$("answer").onsubmit = (event) => {
  event.preventDefault();
  answer($("line").value + "\n");
};
$("line").onkeydown = (event) => {
  if (event.ctrlKey && event.key === "d") {
    event.preventDefault();
    answer(null);
  }
};
function answer(text) {
  if (text !== null) output.add("typed", text);
  $("line").value = "";
  $("answer").hidden = true;
  setStatus("Running…");
  worker.send(text);
}

// Checking while the user writes.

let changed = false; // the program is not the one that has been checked
let timer = null;

function check() {
  clearTimeout(timer);
  timer = setTimeout(() => whenIdle(async () => {
    changed = false;
    const checked = source.value;
    const { text } = await collect("check", file);
    if (source.value === checked) setProblems(problemsIn(text));
  }), 300);
}

function problemsIn(text) {
  return [...text.matchAll(/^main\.loch:(\d+):(\d+): (.*)$/gm)].map(([, line, column, message]) => ({ line: Number(line), column: Number(column), message }));
}

let problems = [];
function setProblems(list) {
  problems = list;
  $("problems").replaceChildren(...list.slice(0, 20).map(({ line, column, message }) => {
    const button = document.createElement("button");
    button.type = "button";
    const place = document.createElement("b");
    place.textContent = `${line}:${column}`;
    const text = document.createElement("span");
    text.textContent = message;
    button.append(place, text);
    button.onclick = () => goTo(line, column);
    return button;
  }));
  showMarks();
}

// Loch counts characters, and the browser UTF-16 units: some characters need two.
function characterAt(text, column) {
  return [...text].slice(0, column - 1).join("").length;
}

function showMarks() {
  const lines = source.value.split("\n");
  const wrong = new Set();
  $("marks").replaceChildren(...problems.filter(({ line }) => line <= lines.length).map(({ line, column }) => {
    wrong.add(line);
    const text = lines[line - 1];
    const from = characterAt(text, column);
    const length = Math.max(1, /^("[^"]*"|\w+|[^\w\s]*)/.exec(text.slice(from))[0].length);
    const mark = document.createElement("i");
    mark.style.cssText = `top: calc(4px + ${line - 1} * var(--row)); left: ${from}ch; width: ${length}ch`;
    return mark;
  }));
  $("gutter").innerHTML = lines.map((_, i) => (wrong.has(i + 1) ? `<span class="wrong">${i + 1}</span>` : i + 1)).join("\n");
}

function goTo(line, column) {
  const lines = source.value.split("\n");
  const text = lines[line - 1] ?? "";
  const position = lines.slice(0, line - 1).reduce((sum, l) => sum + l.length + 1, 0) + characterAt(text, column);
  source.focus({ preventScroll: true });
  source.setSelectionRange(position, position);
  const box = $("scroll");
  box.scrollTop = Math.max(0, (line - 1) * 22 - box.clientHeight / 2);
  box.scrollLeft = 0;
}

// Colors.

const escaped = (text) => text.replace(/[&<>]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;" })[c]);
const keywords = new Set(data.keywords);
const typeNames = new Set(["any", "bool", "byte", "int", "float", "string", "object", "error", "map", "channel", "task", "iter", "comparable", "hashable", "ordered", "number"]);
const constants = new Set(["true", "false", "nil"]);

// colored returns the program as HTML. A string can contain expressions, which can
// contain other strings: colored calls itself, and stops at the brace that ends one.
function colored(text) {
  const token = /\/\/.*|"|\d[\d_]*(?:\.\d+)?(?:[eE][+-]?\d+)?|[\p{L}_][\p{L}\p{N}_]*|[{}]|\/\*|\s+|./uy;
  let position = 0;
  const next = () => {
    token.lastIndex = position;
    const match = token.exec(text);
    if (!match) return null;
    position = token.lastIndex;
    return match[0];
  };
  const wrap = (kind, value) => `<span class="${kind}">${escaped(value)}</span>`;

  const comment = () => {
    const start = position - 2;
    let depth = 1;
    while (depth > 0 && position < text.length) {
      const pair = text.slice(position, position + 2);
      if (pair === "/*") depth++;
      if (pair === "*/") depth--;
      position += pair === "/*" || pair === "*/" ? 2 : 1;
    }
    return wrap("c", text.slice(start, position));
  };
  const string = () => {
    let html = "";
    let start = position - 1;
    while (position < text.length && text[position] !== "\n") {
      if (text[position] === "\\") {
        position += 2;
      } else if (text.startsWith("${", position)) {
        position += 2;
        html += wrap("s", text.slice(start, position)) + expression(true);
        start = position - 1;
      } else if (text[position++] === '"') {
        return html + wrap("s", text.slice(start, position));
      }
    }
    return html + wrap("s", text.slice(start, position));
  };
  const expression = (inString) => {
    let html = "";
    let depth = 0;
    for (let value = next(); value !== null; value = next()) {
      if (value === "{") depth++;
      if (value === "}" && depth-- === 0 && inString) return html;
      if (value.startsWith("//")) html += wrap("c", value);
      else if (value === "/*") html += comment();
      else if (value === '"') html += string();
      else if (/^\d/.test(value)) html += wrap("n", value);
      else if (keywords.has(value)) html += wrap("k", value);
      else if (constants.has(value)) html += wrap("n", value);
      else if (typeNames.has(value) || /^\p{Lu}/u.test(value)) html += wrap("t", value);
      else if (/^[\p{L}_]/u.test(value) && text[position] === "(") html += wrap("f", value);
      else html += escaped(value);
    }
    return html;
  };
  return expression(false);
}

function refresh() {
  $("colors").innerHTML = colored(source.value) + "\n";
  showMarks();
}

// The editor.

source.oninput = () => {
  changed = true;
  problems = problems.filter(({ line }) => line <= source.value.split("\n").length);
  refresh();
  save();
  if (worker.module && !running) check();
};

// insert replaces the selection, in a way that the user can undo.
function insert(text) {
  source.focus({ preventScroll: true });
  if (text === "" ? !document.execCommand("delete") : !document.execCommand("insertText", false, text)) {
    source.setRangeText(text, source.selectionStart, source.selectionEnd, "end");
    source.oninput();
  }
}

function replaceAll(text) {
  if (text === source.value) return;
  const { scrollTop } = $("scroll");
  source.focus({ preventScroll: true });
  source.select();
  insert(text);
  source.setSelectionRange(0, 0);
  $("scroll").scrollTop = scrollTop;
}

let leaving = false; // after Esc, Tab moves to the next control
source.onkeydown = (event) => {
  const { selectionStart: start, selectionEnd: end, value } = source;
  if (event.key === "Tab" && !leaving) {
    event.preventDefault();
    const first = value.lastIndexOf("\n", start - 1) + 1;
    if (start === end && !event.shiftKey) {
      insert("  ");
    } else {
      const lines = value.slice(first, end).split("\n");
      const indented = lines.map((line) => (event.shiftKey ? line.replace(/^ {1,2}/, "") : line && "  " + line)).join("\n");
      source.setSelectionRange(first, end);
      insert(indented);
      if (lines.length > 1) source.setSelectionRange(first, first + indented.length);
    }
  } else if (event.key === "Enter" && !event.ctrlKey && !event.metaKey && !event.isComposing) {
    event.preventDefault();
    const line = value.slice(value.lastIndexOf("\n", start - 1) + 1, start);
    const indent = /^ */.exec(line)[0];
    const opens = /[{([]\s*$/.test(line);
    insert("\n" + indent + (opens ? "  " : ""));
    if (opens && /^[})\]]/.test(value.slice(end))) {
      const position = source.selectionStart;
      insert("\n" + indent);
      source.setSelectionRange(position, position);
    }
  } else if (event.key === "}" && start === end) {
    const line = value.slice(value.lastIndexOf("\n", start - 1) + 1, start);
    if (/^ {2,}$/.test(line)) {
      event.preventDefault();
      source.setSelectionRange(start - 2, start);
      insert("}");
    }
  }
  leaving = event.key === "Escape";
};

document.addEventListener("keydown", (event) => {
  if (event.key === "Enter" && (event.ctrlKey || event.metaKey)) {
    event.preventDefault();
    run();
  }
});

$("run").onclick = run;
$("clear").onclick = () => {
  output.clear();
  if (!running) setStatus("Ready");
};
$("format").onclick = () => whenIdle(async () => {
  const before = source.value;
  const result = await collect("fmt", file);
  if (result.status === 0 && source.value === before) replaceAll(result.files[file]);
  else setProblems(problemsIn(result.text));
});

$("licenses").onclick = () => whenIdle(async () => {
  const { text } = await collect("version", "--licenses");
  output.clear();
  output.add("", text);
  setStatus("Licenses");
  requestAnimationFrame(() => ($("console").scrollTop = 0)); // after output.show
});

for (const [i, { title }] of data.examples.entries()) $("examples").add(new Option(title, i));
$("examples").add(new Option("Your program", "", false, false), 0);
$("examples").firstChild.hidden = true;
$("examples").onchange = () => {
  if ($("examples").value === "") return;
  replaceAll(data.examples[$("examples").value].code);
  $("scroll").scrollTop = 0;
};

// Keeping the program: in the browser, and in links, which contain it compressed.

function save() {
  const example = data.examples.findIndex(({ code }) => code === source.value);
  $("examples").value = example < 0 ? "" : example;
  try {
    localStorage.setItem("loch", source.value);
  } catch { /* the browser does not allow it: the program is only lost with the page */ }
}

async function convert(bytes, stream) {
  return new Uint8Array(await new Response(new Blob([bytes]).stream().pipeThrough(stream)).arrayBuffer());
}
async function linkTo(text) {
  const packed = await convert(new TextEncoder().encode(text), new CompressionStream("deflate-raw"));
  const code = btoa(String.fromCharCode(...packed)).replace(/\+/g, "-").replace(/\//g, "_").replace(/=/g, "");
  return location.href.split("#")[0] + "#" + code;
}
async function programInLink() {
  if (location.hash.length < 2) return null;
  try {
    const packed = Uint8Array.from(atob(location.hash.slice(1).replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0));
    return new TextDecoder().decode(await convert(packed, new DecompressionStream("deflate-raw")));
  } catch {
    return null; // not one of our links
  }
}
$("share").hidden = !location.protocol.startsWith("http"); // a link to a local file is useless to others
$("share").onclick = async () => {
  await navigator.clipboard.writeText(await linkTo(source.value));
  $("share").textContent = "Copied";
  setTimeout(() => { $("share").textContent = "Copy link"; }, 1500);
};

// The shore, and the lines of equal depth: each one is a sum of waves, which are
// smaller and slower far from the land. While a program is running, they move.

const shore = {
  depths: [0, 13, 30, 50, 74], // where each color begins
  lines: [102, 150, 214, 300, 410, 550], // only lines
  time: 0,
  speed: 0,

  draw() {
    const bed = $("bed");
    const box = bed.getBoundingClientRect();
    const across = matchMedia("(max-width: 860px)").matches; // the shore is horizontal
    const [width, height] = across ? [box.height, box.width] : [box.width, box.height];
    if (!bed.childElementCount) {
      for (let i = 0; i < this.depths.length + this.lines.length; i++) {
        bed.append(document.createElementNS("http://www.w3.org/2000/svg", "path"));
      }
    }
    const point = (x, y) => (across ? `${y.toFixed(1)} ${x.toFixed(1)}` : `${x.toFixed(1)} ${y.toFixed(1)}`);
    [...this.depths, ...this.lines].forEach((depth, i) => {
      const offset = (across ? 26 : 34) + depth * (across ? 0.62 : 1);
      const size = 1 + depth / 160;
      const points = [];
      for (let y = -20; y <= height + 20; y += 14) {
        const t = this.time * (1 - i * 0.06);
        const x = offset
          + size * 9 * Math.sin(y / 97 + 0.6 + i * 0.16 + t * 0.5)
          + size * 6 * Math.sin(y / 41 + 2.1 + i * 0.42 - t * 0.8)
          + (i === 0 ? 2.6 : 1.6) * Math.sin(y / 13 + i + t * 1.7);
        points.push(point(x, y));
      }
      const line = "M" + points.join("L");
      const isArea = i < this.depths.length;
      bed.children[i].setAttribute("d", isArea ? `${line}L${point(width + 9, height + 20)}L${point(width + 9, -20)}Z` : line);
    });
  },
  move() {
    if (this.speed > 0 || matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    let before = performance.now();
    this.speed = 0.01;
    const step = (now) => {
      const elapsed = Math.min(now - before, 100) / 1000;
      before = now;
      // It begins and ends gently.
      this.speed = running ? Math.min(1, this.speed + elapsed * 1.5) : this.speed - elapsed * 0.7;
      if (this.speed <= 0) {
        this.speed = 0;
        return;
      }
      this.time += elapsed * this.speed;
      this.draw();
      requestAnimationFrame(step);
    };
    requestAnimationFrame(step);
  },
};
new ResizeObserver(() => shore.draw()).observe($("bed"));

async function begin() {
  let saved = null;
  try {
    saved = localStorage.getItem("loch");
  } catch { /* as in save */ }
  source.value = (await programInLink()) ?? saved ?? data.examples[0].code;
  save();
  refresh();
  try {
    await worker.load();
  } catch (error) {
    setStatus("This browser cannot run the interpreter", true);
    output.add("error", String(error) + "\n");
    return;
  }
  const { text } = await whenIdle(() => collect("version"));
  $("version").textContent = text.trim().replace(/v\S+-(\w{7})\w{5}(\+dirty)?$/, "at commit $1");
  setStatus("Ready");
  $("run").disabled = $("licenses").disabled = false;
  check();
}
begin();
