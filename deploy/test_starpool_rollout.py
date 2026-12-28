import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import call, patch

import starpool_rollout as rollout


SITE = "    proxy_pass http://127.0.0.1:8080;\n" * 2
ORIGINAL = """# Old config
services:
  supplygate:
    image: blue
    pull_policy: never
    environment:
      TEST_VAR: "${SHARED}"
"""


class RolloutTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        root = Path(tmp.name)
        paths = patch.multiple(rollout, SITE=root / "site", OVERRIDE=root / "override",
                               MARKER=root / ".rollout/active")
        paths.start()
        self.addCleanup(paths.stop)
        rollout.SITE.write_text(SITE)
        rollout.OVERRIDE.write_text(ORIGINAL)

    def mock(self, name, **kwargs):
        replacement = patch.object(rollout, name, **kwargs)
        self.addCleanup(replacement.stop)
        return replacement.start()

    def test_compose_round_trip_keeps_shared_settings(self):
        images = {8080: "blue", 8081: "green"}
        green = rollout.compose_override(ORIGINAL, images, 8081)
        blue = rollout.compose_override(green, images, 8080)
        self.assertEqual(green, rollout.compose_override(blue, images, 8081))
        self.assertIn('TEST_VAR: "${SHARED}"', green)
        self.assertEqual(blue.count("STARPOOL_DEPLOY_SLOT"), 2)
        self.assertIn("127.0.0.1:8081:8080", green)
        with self.assertRaises(RuntimeError):
            rollout.compose_override(ORIGINAL + "    command: custom\n", images, 8081)

    def test_mixed_routes_rejected(self):
        with self.assertRaises(RuntimeError):
            rollout.active_port(SITE.replace("8080", "8081", 1))

    def test_drain_waits_for_workers_and_connections(self):
        workers = self.mock("workers", side_effect=[{"1", "2"}, {"2"}, {"2"}])
        run = self.mock("run", side_effect=["established", "", "stopped"])
        self.mock("probe")
        with patch("time.sleep") as sleep:
            rollout.drain(8081, 8080, "1.0.0", {"1"})
        self.assertEqual(workers.call_count, 3)
        self.assertEqual(sleep.call_count, 2)
        self.assertEqual(run.call_args, call("docker", "stop", "--time", "-1", "supplygate-green"))

    def test_drain_keeps_old_if_new_fails(self):
        self.mock("workers", return_value={"2"})
        run = self.mock("run", return_value="")
        self.mock("probe", side_effect=RuntimeError("unhealthy"))
        with self.assertRaises(RuntimeError):
            rollout.drain(8081, 8080, "1.0.0", {"1"})
        self.assertEqual(run.call_count, 1)
        self.assertEqual(run.call_args.args[0], "ss")

    def prepare(self):
        self.mock("build", side_effect=[("1.0.0", "old"), ("1.0.1", "new"), ("1.0.0", "old")])
        self.mock("probe")
        self.mock("image_for", return_value="green")
        self.mock("backup")
        self.mock("check_config")
        self.mock("workers", side_effect=[{"1"}, {"1", "2"}])
        self.drain = self.mock("drain")
        self.ready = self.mock("wait_ready")

        def invoke(*args):
            if "config" in args:
                return json.dumps({"services": {"supplygate": {"image": "blue", "environment": {}}}})
            if "inspect" in args:
                return "blue"
            if "cat" in args:
                return "8080"
            return ""

        self.run = self.mock("run", side_effect=invoke)

    def test_success(self):
        self.prepare()
        rollout.deploy("1.0.1", "new")
        self.assertEqual(rollout.active_port(rollout.SITE.read_text()), 8081)
        self.assertEqual(rollout.MARKER.read_text().strip(), "8081")
        self.drain.assert_called_once_with(8080, 8081, "1.0.1", {"1"})

    def test_failed_candidate_does_not_reload(self):
        self.prepare()
        self.ready.side_effect = RuntimeError("unhealthy")
        with self.assertRaisesRegex(RuntimeError, "unhealthy"):
            rollout.deploy("1.0.1", "new")
        self.assertEqual(rollout.SITE.read_text(), SITE)
        self.assertEqual(rollout.OVERRIDE.read_text(), ORIGINAL)
        self.assertNotIn(call("nginx", "-s", "reload"), self.run.call_args_list)
        self.assertEqual(self.run.call_args, call("docker", "stop", "--time", "-1", "supplygate-green"))

    def test_failed_cutover_drains_candidate_after_rollback(self):
        self.prepare()
        self.ready.side_effect = [None, RuntimeError("wrong version"), None]
        with self.assertRaisesRegex(RuntimeError, "wrong version"):
            rollout.deploy("1.0.1", "new")
        self.assertEqual(rollout.SITE.read_text(), SITE)
        self.assertEqual(rollout.OVERRIDE.read_text(), ORIGINAL)
        self.assertEqual(rollout.MARKER.read_text().strip(), "8080")
        self.assertEqual(self.ready.call_args, call(8080, "1.0.0", True))
        self.drain.assert_called_once_with(8081, 8080, "1.0.0", {"1", "2"})

    def test_rejects_older_release(self):
        self.prepare()
        with self.assertRaisesRegex(RuntimeError, "拒绝覆盖"):
            rollout.deploy("0.0.99", "new")
        self.ready.assert_not_called()


if __name__ == "__main__":
    unittest.main()
