# Compares the languages, and prints all the measurements as JSON: see README.md.
#
# Each program is executed by some processes of each language, in turn, so that a
# temporary slowdown of the computer does not affect only one of them. Each
# process repeats the program: the first time includes the work of a just-in-time
# compiler, and the best one is the speed that it reaches. The compilers need more
# repetitions, which take little time.
import json
import os
import statistics
import subprocess
import sys
import tempfile
import time

PROCESSES = int(os.environ.get("PROCESSES", 3))
STARTS = int(os.environ.get("STARTS", 30))
REPEATS = {"node": 10, "bun": 10}  # for the other languages, 3

PROGRAMS = {
    "fib": 32,
    "loop": 20_000_000,
    "mandelbrot": 500,
    "nbody": 100_000,
    "sieve": 3_000_000,
    "matrix": 250,
    "trees": 200,
    "maps": 2_000_000,
    "strings": 1_000_000,
    "sorting": 300_000,
    "closures": 3_000_000,
    "generators": 2_000_000,
}

# For each language: the command, its environment, the file, the arguments that
# print its version, and a program that prints one line.
LANGUAGES = {
    "loch": (["loch", "run"], {}, "bench.loch", ["loch", "version"], 'println("hello")'),
    "loch-nojit": (["loch", "run"], {"LOCH_JIT": "off"}, "bench.loch", ["loch", "version"], None),
    "lua": (["lua"], {}, "bench.lua", ["lua", "-v"], 'print("hello")'),
    "node": (["node"], {}, "bench.mjs", ["node", "--version"], 'console.log("hello")'),
    "bun": (["bun"], {}, "bench.mjs", ["bun", "--version"], 'console.log("hello")'),
    "python": (["python3"], {}, "bench.py", ["python3", "--version"], 'print("hello")'),
    # The same interpreters with the just-in-time compiler off.
    "node-nojit": (["node", "--jitless"], {}, "bench.mjs", ["node", "--version"], None),
    "bun-nojit": (["bun"], {"BUN_JSC_useJIT": "0"}, "bench.mjs", ["bun", "--version"], None),
}


def output(command, environment):
    process = subprocess.run(command, env={**os.environ, **environment}, capture_output=True, text=True)
    if process.returncode != 0:
        sys.exit(f"{command}: {process.stderr}")
    return process.stdout.strip(), process.stderr.strip()


def progress(text):
    print(text, file=sys.stderr, flush=True)


def main():
    report = {"versions": {}, "startup": {}, "programs": {}}
    for language, (_, environment, _, version, _) in LANGUAGES.items():
        report["versions"][language] = output(version, environment)[0]

    # Whole processes that only print one line.
    with tempfile.TemporaryDirectory() as directory:
        commands = {}
        for language, (command, environment, file, _, hello) in LANGUAGES.items():
            if hello is not None:
                path = os.path.join(directory, "hello" + os.path.splitext(file)[1])
                with open(path, "w") as f:
                    f.write(hello + "\n")
                commands[language] = command + [path]
        times = {language: [] for language in commands}
        for _ in range(STARTS):
            for language, command in commands.items():
                start = time.perf_counter()
                output(command, {})
                times[language].append((time.perf_counter() - start) * 1000)
        for language, command in commands.items():
            memory = output(["/usr/bin/time", "-f", "%M"] + command, {})[1]
            report["startup"][language] = {"ms": times[language], "mb": int(memory) / 1024}

    for program, size in PROGRAMS.items():
        if len(sys.argv) > 1 and program not in sys.argv[1:]:
            continue
        runs = {language: [] for language in LANGUAGES}
        results = {}
        for turn in range(PROCESSES):
            for language, (command, environment, file, _, _) in LANGUAGES.items():
                if turn > 0 and language in ("node-nojit", "bun-nojit"):
                    continue  # they are only a reference, and one process is enough
                repeats = REPEATS.get(language, 3)
                result, *ms = output(command + [file, program, str(size), str(repeats)], environment)[0].split()
                results.setdefault(result, []).append(language)
                runs[language].append([float(x) for x in ms])
        if len(results) != 1:
            sys.exit(f"{program}: different results: {results}")
        report["programs"][program] = {"size": size, "result": next(iter(results)), "languages": {}}
        for language, (command, environment, file, _, _) in LANGUAGES.items():
            memory = output(["/usr/bin/time", "-f", "%M %U %S %e"] + command + [file, program, str(size), "1"], environment)[1]
            peak, user, system, elapsed = memory.splitlines()[-1].split()
            report["programs"][program]["languages"][language] = {
                "best": statistics.median(min(r) for r in runs[language]),
                "first": statistics.median(r[0] for r in runs[language]),
                "mb": int(peak) / 1024,
                "cpu": (float(user) + float(system)) / max(float(elapsed), 0.01),
                "runs": runs[language],
            }
        progress(program + "  " + "  ".join(
            f"{language} {values['best']:.1f}" for language, values in report["programs"][program]["languages"].items()))
    json.dump(report, sys.stdout)


main()
