// Executes the command loch, compiled to WebAssembly, in a Web Worker: the page stays
// responsive in the meantime, and can stop a program by ending the worker.
//
// It is the same command that runs in a terminal. In a browser there is no operating
// system, so this file provides what the command asks for, in the form of the module
// "fs" of Node.js, which Go expects: some files in memory, and a terminal. It must be
// loaded before wasm_exec.js, the part written by the authors of Go, which otherwise
// defines an fs that does nothing.
//
// The page sends these messages:
//
//   {type: "start", module, arguments, files}   executes loch with some arguments
//   {type: "input", text}                       a line typed by the user, or null at the end
//
// and receives:
//
//   {type: "output", stream, bytes}   for the standard output (1) or error (2)
//   {type: "waiting"}                 the program is reading a line
//   {type: "exit", status, files}     the end, with the files as they are now
//   {type: "crash", message}          the browser could not continue the execution
"use strict";

const home = "/home";
let files; // by absolute path: {data, directory, time}
let open; // the open files, by descriptor: {path, position, append}
let nextDescriptor;

// What the program has written, and has not been sent to the page yet. Sending a
// message for each line would be slow.
let output = [];
let lastFlush = 0;
let flushing = null;

let input = []; // the bytes typed by the user and not read yet; null means that there are no others
let reader = null; // the read that is waiting for them

function flush() {
  clearTimeout(flushing);
  flushing = null;
  lastFlush = performance.now();
  for (const { stream, parts } of output) {
    const bytes = new Uint8Array(parts.reduce((size, part) => size + part.length, 0));
    let position = 0;
    for (const part of parts) {
      bytes.set(part, position);
      position += part.length;
    }
    postMessage({ type: "output", stream, bytes }, [bytes.buffer]);
  }
  output = [];
}

function print(stream, bytes) {
  const last = output[output.length - 1];
  if (last && last.stream === stream) last.parts.push(bytes);
  else output.push({ stream, parts: [bytes] });
  // The timer only works when the program waits for something: a program that is
  // computing never returns to the browser.
  if (performance.now() - lastFlush > 30) flush();
  else flushing ??= setTimeout(flush, 30);
}

function failure(code) {
  const error = new Error(code);
  error.code = code;
  return error;
}

const parent = (path) => path.slice(0, path.lastIndexOf("/")) || "/";

function find(path) {
  const file = files.get(path);
  if (!file) throw failure("ENOENT");
  return file;
}

function statusOf(file) {
  const size = file.directory ? 0 : file.data.length;
  return {
    dev: 0, ino: 0, mode: file.directory ? 0o40755 : 0o100644, nlink: 1, uid: 0, gid: 0, rdev: 0,
    size, blksize: 4096, blocks: Math.ceil(size / 512), atimeMs: file.time, mtimeMs: file.time, ctimeMs: file.time,
    isDirectory: () => Boolean(file.directory),
  };
}

function resize(file, length) {
  const data = new Uint8Array(length);
  data.set(file.data.subarray(0, length));
  file.data = data;
  file.time = Date.now();
}

// deliver gives the input to the read that is waiting for it, if both exist.
function deliver() {
  if (!reader || input.length === 0) return;
  const { buffer, offset, length, callback } = reader;
  reader = null;
  if (input[0] === null) {
    callback(null, 0); // the end of the file
    return;
  }
  const part = input[0].subarray(0, length);
  buffer.set(part, offset);
  if (part.length === input[0].length) input.shift();
  else input[0] = input[0].subarray(part.length);
  callback(null, part.length);
}

const operations = {
  open(path, flags) {
    const { O_CREAT, O_EXCL, O_TRUNC, O_APPEND, O_DIRECTORY } = globalThis.fs.constants;
    let file = files.get(path);
    if (file && flags & O_CREAT && flags & O_EXCL) throw failure("EEXIST");
    if (!file) {
      if (!(flags & O_CREAT) || !files.get(parent(path))?.directory) throw failure("ENOENT");
      file = { data: new Uint8Array(0), time: Date.now() };
      files.set(path, file);
    }
    if (flags & O_DIRECTORY && !file.directory) throw failure("ENOTDIR");
    if (flags & O_TRUNC) resize(file, 0);
    open.set(nextDescriptor, { path, file, position: 0, append: Boolean(flags & O_APPEND) });
    return nextDescriptor++;
  },
  close(descriptor) { open.delete(descriptor); },
  write(descriptor, buffer, offset, length, position) {
    const bytes = buffer.slice(offset, offset + length);
    if (descriptor === 1 || descriptor === 2) {
      print(descriptor, bytes);
      return length;
    }
    const entry = open.get(descriptor);
    if (!entry) throw failure("EBADF");
    const { file } = entry;
    const start = position ?? (entry.append ? file.data.length : entry.position);
    if (start + length > file.data.length) resize(file, start + length);
    file.data.set(bytes, start);
    if (position === null) entry.position = start + length;
    return length;
  },
  stat: (path) => statusOf(find(path)),
  lstat: (path) => statusOf(find(path)),
  fstat(descriptor) {
    if (descriptor <= 2) return { ...statusOf({ data: [], time: 0 }), mode: 0o20620 }; // a terminal
    return statusOf(open.get(descriptor).file);
  },
  readdir(path) {
    if (!find(path).directory) throw failure("ENOTDIR");
    return [...files.keys()].filter((name) => name !== "/" && parent(name) === path).map((name) => name.slice(name.lastIndexOf("/") + 1));
  },
  mkdir(path) {
    if (files.has(path)) throw failure("EEXIST");
    if (!find(parent(path)).directory) throw failure("ENOTDIR");
    files.set(path, { directory: true, time: Date.now() });
  },
  unlink(path) {
    if (find(path).directory) throw failure("EISDIR");
    files.delete(path);
  },
  rmdir(path) {
    if (!find(path).directory) throw failure("ENOTDIR");
    if (operations.readdir(path).length > 0) throw failure("ENOTEMPTY");
    files.delete(path);
  },
  rename(from, to) {
    find(from);
    find(parent(to));
    for (const [path, file] of [...files]) {
      if (path === from || path.startsWith(from + "/")) {
        files.delete(path);
        files.set(to + path.slice(from.length), file);
      }
    }
  },
  truncate(path, length) { resize(find(path), length); },
  ftruncate(descriptor, length) { resize(open.get(descriptor).file, length); },
  fsync() {},
  chmod() {},
  fchmod() {},
  utimes() {},
};

// Go calls the functions of fs with a callback, which receives an error or the result.
globalThis.fs = {
  constants: { O_RDONLY: 0, O_WRONLY: 1, O_RDWR: 2, O_CREAT: 64, O_EXCL: 128, O_TRUNC: 512, O_APPEND: 1024, O_DIRECTORY: 65536 },
  // Only used by Go itself, to describe an error of its own before stopping.
  writeSync(descriptor, buffer) {
    print(descriptor, buffer.slice());
    return buffer.length;
  },
  read(descriptor, buffer, offset, length, position, callback) {
    if (descriptor === 0) {
      reader = { buffer, offset, length, callback };
      if (input.length === 0) {
        flush();
        postMessage({ type: "waiting" });
      }
      deliver();
      return;
    }
    const entry = open.get(descriptor);
    if (!entry || entry.file.directory) {
      callback(failure(entry ? "EISDIR" : "EBADF"));
      return;
    }
    const start = position ?? entry.position;
    const part = entry.file.data.subarray(start, start + length);
    buffer.set(part, offset);
    if (position === null) entry.position = start + part.length;
    callback(null, part.length);
  },
};
for (const [name, operation] of Object.entries(operations)) {
  globalThis.fs[name] = (...parameters) => {
    const callback = parameters.pop();
    let result;
    try {
      // Go gives the paths as the program has written them.
      result = operation(...parameters.map((value) => typeof value === "string" ? globalThis.path.resolve(value) : value));
    } catch (error) {
      callback(error.code ? error : failure("EIO"));
      return;
    }
    callback(null, result);
  };
}
for (const name of ["chown", "fchown", "lchown", "link", "readlink", "symlink"]) {
  globalThis.fs[name] = (...parameters) => parameters.pop()(failure("ENOSYS"));
}

globalThis.path = {
  resolve(path) {
    const parts = [];
    for (const part of (path.startsWith("/") ? path : home + "/" + path).split("/")) {
      if (part === "..") parts.pop();
      else if (part !== "" && part !== ".") parts.push(part);
    }
    return "/" + parts.join("/");
  },
};
globalThis.process = {
  pid: 1, ppid: 0, getuid: () => 0, getgid: () => 0, geteuid: () => 0, getegid: () => 0, getgroups: () => [],
  umask: () => 0o22, cwd: () => home, chdir() { throw failure("ENOSYS"); },
};

async function start(message) {
  const now = Date.now();
  files = new Map([["/", { directory: true, time: now }], [home, { directory: true, time: now }], ["/tmp", { directory: true, time: now }]]);
  for (const [name, text] of Object.entries(message.files)) {
    files.set(`${home}/${name}`, { data: new TextEncoder().encode(text), time: now });
  }
  open = new Map();
  nextDescriptor = 3;
  input = [];
  reader = null;

  const go = new Go();
  go.argv = ["loch", ...message.arguments];
  go.env = { HOME: home, TMPDIR: "/tmp" };
  let status = 0;
  go.exit = (code) => { status = code; };
  try {
    await go.run(await WebAssembly.instantiate(message.module, go.importObject));
  } catch (error) {
    flush();
    postMessage({ type: "crash", message: String(error) });
    return;
  }
  // Go leaves its timers behind: they would wake up a program that has ended, which is
  // an error, during the next command.
  for (const timer of go._scheduledTimeouts.values()) clearTimeout(timer);
  go._scheduledTimeouts.clear();
  flush();
  const decoder = new TextDecoder();
  const texts = {};
  for (const [path, file] of files) {
    if (!file.directory && path.startsWith(home + "/")) texts[path.slice(home.length + 1)] = decoder.decode(file.data);
  }
  postMessage({ type: "exit", status, files: texts });
}

globalThis.onmessage = ({ data }) => {
  if (data.type === "start") {
    start(data);
  } else {
    input.push(data.text === null ? null : new TextEncoder().encode(data.text));
    deliver();
  }
};
