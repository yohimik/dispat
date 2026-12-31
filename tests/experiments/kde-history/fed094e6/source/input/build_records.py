"""Read the dependency and linker records written by CMake's generator."""
import re
import shlex
import subprocess


def generator(build):
    cache = (build / "CMakeCache.txt").read_text()
    match = re.search(r"^CMAKE_GENERATOR:INTERNAL=(.+)$", cache, re.MULTILINE)
    if not match or match[1] not in {"Ninja", "Unix Makefiles"}:
        raise ValueError("KDE witness requires a supported CMake generator")
    return match[1]


def ninja_tool(build, tool, env):
    return subprocess.run(["ninja", "-t", tool], cwd=build, env=env, check=True,
                          capture_output=True, text=True).stdout


def header_paths(build, kind, env):
    if kind == "Ninja":
        valid = False
        for line in ninja_tool(build, "deps", env).splitlines():
            if line.startswith("    "):
                if valid and line.strip():
                    yield build / line.strip()
            else:
                valid = line.endswith("(VALID)")
    else:
        for record in sorted(build.rglob("*.d")):
            text = record.read_text().replace("\\\n", " ")
            _, delimiter, dependencies = text.splitlines()[0].partition(":")
            if not delimiter:
                raise ValueError(f"invalid compiler dependency record {record}")
            for item in shlex.split(dependencies, comments=False):
                yield build / item


def commands(build, kind, env):
    if kind == "Ninja":
        for line in ninja_tool(build, "commands", env).splitlines():
            yield build, line
    else:
        for record in sorted(build.rglob("link.txt")):
            for line in record.read_text().splitlines():
                yield record.parents[2], line


def link_commands(build, kind, env):
    for directory, command in commands(build, kind, env):
        lexer = shlex.shlex(command, posix=True, punctuation_chars=";&|")
        lexer.whitespace_split = True
        lexer.commenters = ""
        segment = []
        for word in [*lexer, "&&"]:
            if word not in {"&&", "||", ";", "|"}:
                segment.append(word)
                continue
            if segment[:1] == ["cd"] and len(segment) == 2:
                directory = directory / segment[1]
            elif "-o" in segment and "-c" not in segment:
                index = segment.index("-o")
                if index + 1 < len(segment):
                    target = directory / segment[index + 1]
                    if target.is_file():
                        yield directory, target.resolve(), segment
            segment = []


def library_arguments(directory, arguments):
    search = []
    pending = iter(arguments)
    for word in pending:
        if word == "-L":
            search.append(directory / next(pending))
        elif word.startswith("-L") and len(word) > 2:
            search.append(directory / word[2:])
    pending = iter(arguments)
    for word in pending:
        if word == "-l":
            word = "-l" + next(pending)
        if word.startswith("-l") and len(word) > 2:
            name = word[3:] if word.startswith("-l:") else f"lib{word[2:]}.so"
            found = next((path / name for path in search if (path / name).is_file()), None)
            yield found, name
        elif not word.startswith("-") and re.search(r"\.so(?:\.[^/]+)?$", word):
            yield directory / word, word.rsplit("/", 1)[-1]
