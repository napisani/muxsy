"""Check that targeted production faults fail the intended regression assertions."""

import json
from pathlib import Path
import shutil
import subprocess
from tempfile import TemporaryDirectory
import unittest

ROOT = Path(__file__).resolve().parents[2]


def run(command, cwd, evidence=()):
    result = subprocess.run(command, cwd=cwd, capture_output=True, text=True)
    output = result.stdout + result.stderr
    if not evidence and result.returncode == 0:
        return
    if evidence and result.returncode == 1 and all(s in output for s in evidence):
        return
    raise AssertionError(f"Unexpected result ({result.returncode}): {' '.join(command)}\n{output}")


def mutate(source, dest, before, after):
    original = source.read_text()
    if original.count(before) != 1:
        raise AssertionError(f"Mutation site changed: {source}")
    dest.write_text(original.replace(before, after))


class MutationTests(unittest.TestCase):
    def setUp(self):
        directory = TemporaryDirectory(prefix="muxsy-mutations-")
        self.addCleanup(directory.cleanup)
        self.scratch = Path(directory.name)

    def test_replayed_removal_preserves_snapshot_row(self):
        name = "TestReplayedRemovalCannotDeleteTheSnapshotRow"
        command = ["go", "test", "-count=1", "-run", "^" + name + "$", "./api/apiclient"]
        run(command, ROOT)
        source = ROOT / "api/apiclient/mirror.go"
        mutant = self.scratch / "mirror.go"
        mutate(source, mutant, "event.Seq <= m.seq", "event.Seq < m.seq")
        overlay = self.scratch / "overlay.json"
        overlay.write_text(json.dumps({"Replace": {str(source): str(mutant)}}))
        run(command[:2] + [f"-overlay={overlay}"] + command[2:], ROOT,
            ("--- FAIL: " + name, "replayed removal changed the snapshot row: []"))
        run(command, ROOT)

    def test_diff_excerpt_uses_selected_side(self):
        web = ROOT / "web"
        target = Path("model/source/diffAnchor.ts")
        suite = "model/source/diffAnchor.test.ts"
        name = "uses only the chosen side"
        command = ["bun", "run", "test", f"./{suite}", "-t", name]
        run(command, web)
        work = self.scratch / "web"
        (work / target.parent).mkdir(parents=True)
        for path in ["package.json", "bunfig.toml", "test-setup.ts", suite]:
            shutil.copy(web / path, work / path)
        (work / "node_modules").symlink_to(web / "node_modules", target_is_directory=True)
        mutate(web / target, work / target, "line.before : line.after", "line.after : line.before")
        run(command, work, (f"(fail) anchoring diff lines > {name}", "toEqual(expected)", "old", "new", "extra"))
        run(command, web)
