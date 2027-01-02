import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[1]


class GoCLI(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        selected = os.environ.get("TEST_CLI_LANGUAGE")
        config = json.loads((ROOT / "template.json").read_text(encoding="utf-8"))
        if selected == "none":
            raise unittest.SkipTest("CLI toolchains disabled by TEST_CLI_LANGUAGE=none")
        if config.get("language") != "go":
            raise unittest.SkipTest("initialized template does not select Go")
        if shutil.which("go") is None:
            if selected is not None:
                raise RuntimeError("selected Go toolchain unavailable")
            raise unittest.SkipTest("Go toolchain unavailable")
        scratch = tempfile.TemporaryDirectory(prefix=".cli-test path ", dir=Path(__file__).parent)
        cls.addClassCleanup(scratch.cleanup)
        cls.root = Path(scratch.name)
        source = cls.root / "source"
        shutil.copytree(ROOT / "cli", source)
        cls.executable = cls.root / "executables with spaces" / config["cli"]
        cls.executable.parent.mkdir()
        env = os.environ.copy()
        env.pop("GOOS", None)
        env.pop("GOARCH", None)
        env.update(
            CGO_ENABLED="0",
            GOCACHE=str(cls.root / "go-cache"),
            GOTOOLCHAIN="local",
        )
        result = subprocess.run(
            ["go", "build", "-o", str(cls.executable), "."],
            cwd=source, env=env, capture_output=True, timeout=900,
        )
        if result.returncode:
            raise RuntimeError(
                "build failed\n"
                + result.stdout.decode("utf-8", errors="replace")
                + result.stderr.decode("utf-8", errors="replace")
            )

    def run_cli(self, *arguments):
        return subprocess.run(
            [os.fspath(self.executable), *arguments], capture_output=True, timeout=10
        )

    def test_version(self):
        result = self.run_cli("--version")
        self.assertEqual(result.returncode, 0)
        self.assertEqual(result.stdout, b'{"protocol":1,"version":"21.0.5"}\n')
        self.assertEqual(result.stderr, b"")

    def test_capabilities(self):
        result = self.run_cli("capabilities", "--device", "tcp://127.0.0.1:9100?driver=escpos")
        self.assertEqual(result.returncode, 0)
        value = json.loads(result.stdout)
        self.assertEqual(value["protocol"], 1)
        self.assertEqual(value["driver"], "escpos")
        self.assertIn("text", value["features"])
        self.assertEqual(value["columns"], 48)

    def test_render_and_drawer(self):
        job = self.root / "job.json"
        job.write_text(json.dumps({"schema": 1, "ops": [
            {"op": "text", "value": "Hello"},
            {"op": "drawer", "pin": 1, "ms": 100},
        ]}), encoding="utf-8")
        out = self.root / "out.bin"
        result = self.run_cli(
            "render", "--device", "tcp://127.0.0.1:1?driver=escpos",
            "--job", os.fspath(job), "--out", os.fspath(out),
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        payload = json.loads(result.stdout)
        self.assertEqual(payload["delivery"], "not_sent")
        self.assertEqual(out.stat().st_size, payload["bytes"])
        self.assertIn(b"\x1bp", out.read_bytes())

    def test_validation_errors(self):
        for arguments in ([], ["nope"], ["capabilities"],
                          ["capabilities", "--device", "tcp://h?driver=bogus"],
                          ["render", "--device", "tcp://h?driver=escpos", "--job", "/missing"]):
            with self.subTest(arguments=arguments):
                result = self.run_cli(*arguments)
                self.assertEqual(result.returncode, 2)
                self.assertEqual(result.stdout, b"")
                error = json.loads(result.stderr)
                self.assertEqual(error["protocol"], 1)
                self.assertEqual(error["error"]["delivery"], "not_sent")


if __name__ == "__main__":
    unittest.main()
