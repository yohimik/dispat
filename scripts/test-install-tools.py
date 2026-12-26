#!/usr/bin/env python3
"""Exercise the scoped bootstrap through the real dispat config resolver."""
import os
from pathlib import Path
import shutil
import struct
import subprocess
import sys
import tempfile
import unittest

ELF_MACHINE_X86_64 = 62
ELF_MACHINE_AARCH64 = 183
PT_INTERP = 3
PT_GNU_STACK = 0x6474E551
MUSL_STACK_BYTES = 0x100000
WANTED_STACK_BYTES = 0x800000
ELF_HEADER_BYTES = 64
PROGRAM_HEADER_BYTES = 56
PROGRAM_HEADER_MEMSZ_OFFSET = 40
ON_LINUX = sys.platform.startswith('linux')


def elf_executable(machine, headers):
    """A 64-bit little-endian ELF header and program headers, nothing else.

    headers is a list of (type, memsz) pairs."""
    ident = b'\x7fELF' + bytes([2, 1, 1]) + bytes(9)
    head = ident + struct.pack('<HHIQQQIHHHHHH', 2, machine, 1, 0, ELF_HEADER_BYTES, 0, 0,
                               ELF_HEADER_BYTES, PROGRAM_HEADER_BYTES, len(headers), 0, 0, 0)
    return head + b''.join(struct.pack('<IIQQQQQQ', kind, 6, 0, 0, 0, 0, memsz, 16)
                           for kind, memsz in headers)


def stack_header_memsz(path):
    """The memsz of the second program header, where elf_executable puts PT_GNU_STACK."""
    data = Path(path).read_bytes()
    at = ELF_HEADER_BYTES + PROGRAM_HEADER_BYTES + PROGRAM_HEADER_MEMSZ_OFFSET
    return struct.unpack_from('<Q', data, at)[0]


class ToolInstallTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix="dispat tooling ' space ")
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name).resolve()
        source = Path(__file__).resolve().parent.parent
        for file in ('tools/bootstrap.yaml', 'scripts/install-tools.sh'):
            target = self.root / file
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(source / file, target)
        shutil.copytree(source / '.aqua', self.root / '.aqua')
        toolchain = self.root / 'toolchain'
        for folder in ('bin', 'lib', 'src'):
            (toolchain / folder).mkdir(parents=True)
        self.tinygo = toolchain / 'bin/tinygo'
        self.tinygo.write_bytes(elf_executable(ELF_MACHINE_AARCH64, [(PT_INTERP, 0), (PT_GNU_STACK, 0)]))
        self.log = self.root / 'calls'
        self.aqua = self.root / 'aqua-mock'
        self.aqua.write_text('''#!/bin/sh
set -eu
printf '%s\\n' "$*" >> "$TOOL_TEST_LOG"
[ "$AQUA_POLICY_CONFIG" = "$TOOL_TEST_ROOT/.aqua/aqua-policy.yaml" ]
case "$3" in
  install) test "${TOOL_TEST_FAIL:-}" != install ;;
  cp) touch "$7/crier" ;;
  which) printf '%s/toolchain/bin/tinygo\\n' "$TOOL_TEST_ROOT" ;;
  *) exit 31 ;;
esac
''')
        self.aqua.chmod(0o755)
        self.dispat = self.root / 'dispat-mock'
        self.dispat.write_text('''#!/bin/sh
set -eu
if [ "$1" != install ]; then exec "$TOOL_TEST_DISPAT" "$@"; fi
printf '%s\\n' "$*" >> "$TOOL_TEST_LOG"
[ "$2" = aquaproj/aqua ] && [ "$3" = --release ] && [ "$4" = v2.63.0 ]
shift 4
while [ "$#" -gt 0 ]; do
  if [ "$1" = --bin-dir ]; then cp "$TOOL_TEST_AQUA" "$2/aqua"; exit; fi
  shift
done
exit 32
''')
        self.dispat.chmod(0o755)
        self.env = {**os.environ, 'DISPAT_BIN': str(self.dispat),
                    'TOOL_TEST_DISPAT': os.environ.get('DISPAT_TEST_BINARY', shutil.which('dispat') or 'dispat'),
                    'TOOL_TEST_ROOT': str(self.root), 'TOOL_TEST_AQUA': str(self.aqua),
                    'TOOL_TEST_LOG': str(self.log)}

    def run_install(self, tool, destination='output tools', **env):
        return subprocess.run(['sh', str(self.root / 'scripts/install-tools.sh'), tool, destination],
                              cwd=self.root, env={**self.env, **env}, capture_output=True, text=True)

    def test_all_tools_in_minimal_non_git_context(self):
        result = self.run_install('all')
        self.assertEqual(result.returncode, 0, result.stderr)
        destination = self.root / 'output tools'
        self.assertTrue((destination / 'crier').is_file())
        self.assertEqual((destination / 'tinygo').resolve(), self.root / 'toolchain')
        self.assertIn('--release v2.63.0', self.log.read_text())

    def test_selected_tool_and_failure_stop(self):
        result = self.run_install('crier', TOOL_TEST_FAIL='install')
        self.assertNotEqual(result.returncode, 0)
        self.assertIn('install --tags crier', self.log.read_text())
        self.assertFalse((self.root / 'output tools/crier').exists())

    def test_tinygo_preserves_existing_directory(self):
        target = self.root / 'output tools/tinygo'
        target.mkdir(parents=True)
        (target / 'keep').write_text('original')
        result = self.run_install('tinygo')
        self.assertNotEqual(result.returncode, 0)
        self.assertIn('refusing to replace', result.stderr)
        self.assertEqual((target / 'keep').read_text(), 'original')

    @unittest.skipUnless(ON_LINUX, 'the TinyGo thread stack is checked on Linux hosts only')
    def test_tinygo_static_amd64_release_gets_8_mib_thread_stacks(self):
        self.tinygo.write_bytes(elf_executable(ELF_MACHINE_X86_64, [(1, 0), (PT_GNU_STACK, MUSL_STACK_BYTES)]))
        result = self.run_install('tinygo')
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn('raised', result.stdout)
        self.assertEqual(stack_header_memsz(self.tinygo), WANTED_STACK_BYTES)
        again = self.run_install('tinygo')
        self.assertEqual(again.returncode, 0, again.stderr)
        self.assertIn('already asks for %d bytes' % WANTED_STACK_BYTES, again.stdout)

    @unittest.skipUnless(ON_LINUX, 'the TinyGo thread stack is checked on Linux hosts only')
    def test_tinygo_dynamic_release_is_left_alone(self):
        before = self.tinygo.read_bytes()
        result = self.run_install('tinygo')
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn('dynamically linked', result.stdout)
        self.assertEqual(self.tinygo.read_bytes(), before)

    @unittest.skipUnless(ON_LINUX, 'the TinyGo thread stack is checked on Linux hosts only')
    def test_tinygo_unknown_binary_is_refused(self):
        cases = {
            'not an ELF executable': b'#!/bin/sh\n',
            'not x86-64': elf_executable(ELF_MACHINE_AARCH64, [(1, 0), (PT_GNU_STACK, MUSL_STACK_BYTES)]),
            'without a PT_GNU_STACK header': elf_executable(ELF_MACHINE_X86_64, [(1, 0)]),
            'not the %d this check knows' % MUSL_STACK_BYTES:
                elf_executable(ELF_MACHINE_X86_64, [(1, 0), (PT_GNU_STACK, 2 * MUSL_STACK_BYTES)]),
        }
        for reason, content in cases.items():
            with self.subTest(reason=reason):
                self.tinygo.write_bytes(content)
                shutil.rmtree(self.root / 'output tools', ignore_errors=True)
                result = self.run_install('tinygo')
                self.assertNotEqual(result.returncode, 0)
                self.assertIn(reason, result.stderr)
                self.assertEqual(self.tinygo.read_bytes(), content)
                self.assertFalse((self.root / 'output tools/tinygo').exists())

    def test_invalid_selection_has_no_side_effects(self):
        result = self.run_install('unknown')
        self.assertEqual(result.returncode, 2)
        self.assertFalse(self.log.exists())
        self.assertFalse((self.root / 'output tools').exists())

    def test_empty_destination_is_refused(self):
        result = self.run_install('crier', destination='')
        self.assertEqual(result.returncode, 2, result.stderr)
        self.assertIn('empty destination', result.stderr)
        self.assertFalse(self.log.exists())

    def test_empty_bin_dir_is_refused(self):
        result = subprocess.run(['sh', str(self.root / 'scripts/install-tools.sh'), 'crier'],
                                cwd=self.root, env={**self.env, 'DISPAT_BIN_DIR': ''},
                                capture_output=True, text=True)
        self.assertEqual(result.returncode, 2, result.stderr)
        self.assertIn('DISPAT_BIN_DIR is set but empty', result.stderr)
        self.assertFalse(self.log.exists())

    def test_config_refuses_an_empty_destination_variable(self):
        """A caller reaching the config directly gets the wrapper's answer."""
        result = subprocess.run(
            [self.env['TOOL_TEST_DISPAT'], '--root', str(self.root),
             '--config', 'tools/bootstrap.yaml', 'exec', 'install-tools', '--in', 'root'],
            cwd=self.root, env={**self.env, 'DISPAT_TOOL_DESTINATION': ''},
            capture_output=True, text=True)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn('DISPAT_TOOL_DESTINATION is set but empty',
                      result.stdout + result.stderr)
        self.assertFalse(self.log.exists())


if __name__ == '__main__':
    unittest.main()
