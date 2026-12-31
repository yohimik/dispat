from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from build_records import header_paths
from provider import entries
from witness import provider_headers, provider_links, verify_config_location, ProviderPrefixMismatch


class WitnessTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name).resolve()
        self.build = self.root / "build"
        self.build.mkdir()
        self.install = self.root / "install"
        self.header = self.install / "include/KDEGames/Game.h"
        self.library = self.install / "lib/libKDEGames6.so.6"
        for file in (self.header, self.library):
            file.parent.mkdir(parents=True, exist_ok=True)
            file.write_text(file.name)
        self.alias = self.library.with_name("libKDEGames6.so")
        self.alias.symlink_to(self.library.name)
        self.expected = entries(self.install)
        self.plugin = self.build / "plugins/game.so"
        self.plugin.parent.mkdir()
        self.plugin.touch()

    def test_ninja_dependencies_ignore_stale_entries(self):
        output = f"bad.o: #deps 1, deps mtime 0 (STALE)\n    /x.h\ngood.o: #deps 1, deps mtime 1 (VALID)\n    {self.header}\n"
        with patch("build_records.ninja_tool", return_value=output):
            self.assertEqual(list(header_paths(self.build, "Ninja", {})), [self.header])
            proof = provider_headers(self.build, "Ninja", {}, self.install, self.expected)
        self.assertEqual(proof[str(self.header)]["sha256"], self.expected["include/KDEGames/Game.h"]["sha256"])

    def test_make_dependencies_exclude_dummy_rules_and_refuse_shadow(self):
        shadow = self.root / "shadow/include/KDEGames/Game.h"
        dep = self.build / "game.d"
        dep.write_text(f"game.o: {self.header}\n{shadow}:\n")
        self.assertEqual(list(header_paths(self.build, "Unix Makefiles", {})), [self.header])
        dep.write_text(f"game.o: {self.header} {shadow}\n")
        with self.assertRaisesRegex(ValueError, "shadows provider header"):
            provider_headers(self.build, "Unix Makefiles", {}, self.install, self.expected)

    def test_ninja_plugin_proves_needed_and_exact_runtime_library(self):
        line = f": && /usr/bin/c++ -shared -o plugins/game.so {self.alias} && :"
        with patch("build_records.ninja_tool", return_value=line), \
             patch("witness.dynamic_tags", side_effect=[{self.library.name}, {self.library.name}]), \
             patch("witness.loaded_libraries", return_value={self.library.name: str(self.library)}):
            proof = provider_links(self.build, "Ninja", {}, self.install, self.expected)
        self.assertEqual(proof[str(self.plugin)][self.library.name]["link"]["path"], str(self.library))

    def test_make_link_refuses_runtime_shadow_even_with_matching_name(self):
        record = self.build / "plugins/CMakeFiles/game.dir/link.txt"
        record.parent.mkdir(parents=True)
        record.write_text(f"/usr/bin/c++ -shared -o game.so -L{self.alias.parent} -lKDEGames6\n")
        shadow = self.root / self.library.name
        shadow.write_bytes(self.library.read_bytes())
        with patch("witness.dynamic_tags", side_effect=[{self.library.name}, {self.library.name}]), \
             patch("witness.loaded_libraries", return_value={self.library.name: str(shadow)}):
            with self.assertRaisesRegex(ValueError, "outside its prefix"):
                provider_links(self.build, "Unix Makefiles", {}, self.install, self.expected)

    def test_shared_cmake_location_refuses_only_actual_shadow(self):
        cache_file = self.build / "CMakeCache.txt"
        cache_file.write_text(f"KDEGames6_DIR:PATH={self.root / 'shadow'}\n")
        with self.assertRaises(ProviderPrefixMismatch) as mismatch:
            verify_config_location(cache_file, "KDEGames6", self.install)
        self.assertEqual(mismatch.exception.selected, self.root / "shadow")
        cache_file.write_text("KDEGames6_DIR:PATH=KDEGames6_DIR-NOTFOUND\n")
        with self.assertRaisesRegex(ValueError, "absolute package directory"):
            verify_config_location(cache_file, "KDEGames6", self.install)
