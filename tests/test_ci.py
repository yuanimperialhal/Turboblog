"""Contracts for the read-only CI workflow and its release handoff."""

import json
import re
import subprocess
import sys
from pathlib import Path

import pytest
import yaml


@pytest.fixture(scope="module")
def ci():
    path = Path(__file__).resolve().parents[1] / ".github/workflows/ci.yml"
    return yaml.load(path.read_text(encoding="utf-8"), Loader=yaml.BaseLoader)


def commands(job):
    return "\n".join(step["run"] for step in job["steps"] if "run" in step)


def test_ci_triggers_and_permissions(ci):
    events = ci["on"]
    assert set(events) == {"pull_request", "push", "merge_group", "workflow_dispatch", "workflow_call"}
    assert events["push"] == {"branches": ["**"]}
    assert ci["permissions"] == {"contents": "read"}
    cancel = ci["concurrency"]["cancel-in-progress"]
    assert "github.event_name == 'pull_request'" in cancel
    assert "github.event_name == 'push' && github.ref_type == 'branch'" in cancel
    assert "github.ref != 'refs/heads/master'" in cancel
    for job in ci["jobs"].values():
        assert int(job["timeout-minutes"]) > 0
        assert "permissions" not in job and "continue-on-error" not in job
        for step in job["steps"]:
            assert "continue-on-error" not in step
            if "uses" in step:
                assert re.fullmatch(r"actions/[\w-]+@[0-9a-f]{40}", step["uses"])
                if step["uses"].startswith("actions/checkout@"):
                    assert step["with"]["persist-credentials"] == "false"


def test_ci_checks_each_locked_node_project(ci):
    for name in ("frontend", "agent"):
        job = ci["jobs"][name]
        assert job["defaults"]["run"]["working-directory"] == name
        setup = next(s for s in job["steps"] if s.get("uses", "").startswith("actions/setup-node@"))
        assert setup["with"]["cache-dependency-path"] == f"{name}/package-lock.json"
        assert commands(job).index("npm ci") < commands(job).index("npm test")
    assert "npm run build" in commands(ci["jobs"]["frontend"])


def test_ci_runs_both_databases_and_launchers(ci):
    backend = ci["jobs"]["backend"]
    assert backend["services"]["postgres"]["image"].startswith("pgvector/pgvector:pg17")
    assert "127.0.0.1" in backend["env"]["TEST_DATABASE_URL"]
    runs = commands(backend)
    assert runs.index("CREATE EXTENSION") < runs.index("go -C backend test -race -count=1 -mod=readonly ./...")
    assert "go -C backend build -mod=readonly ./..." in runs
    assert "vector WITH SCHEMA public" in runs
    assert runs.index("npm --prefix agent run build") < runs.index("node scripts/smoke-agent.mjs")
    integration = ci["jobs"]["integration"]
    assert {"ubuntu-latest", "windows-latest"} <= set(integration["strategy"]["matrix"]["os"])
    assert "TEST_DATABASE_URL" not in integration.get("env", {})
    for command in ("npm run smoke", "bootstrap.test.mjs", "prepare.test.mjs", "launch.test.mjs"):
        assert command in commands(integration)


def test_ci_only_exports_tested_images_for_release_tags(ci):
    steps = ci["jobs"]["images"]["steps"]
    build = next(i for i, step in enumerate(steps) if "bash scripts/ci-images.sh" in step.get("run", ""))
    uploads = [i for i, step in enumerate(steps) if step.get("uses", "").startswith("actions/upload-artifact@")]
    assert len(uploads) == 1 and uploads[0] > build
    upload = steps[uploads[0]]
    assert upload["if"] == "github.event_name == 'push' && startsWith(github.ref, 'refs/tags/v')"
    assert upload["with"]["name"] == "tested-images"
    assert upload["with"]["path"] == "${{ runner.temp }}/turboblog-images.tar"
    assert upload["with"]["if-no-files-found"] == "error"
    assert upload["with"]["compression-level"] == "0"


@pytest.mark.parametrize("result", ["success", "failure", "cancelled", "skipped"])
def test_ci_gate_requires_all_jobs_to_succeed(ci, result):
    jobs = ci["jobs"]
    gate = jobs["gate"]
    assert gate["name"] == "CI gate"
    assert gate["if"] == "always()"
    assert set(gate["needs"]) == set(jobs) - {"gate"}
    assert {"frontend", "agent", "backend", "integration", "checks", "images"} <= set(gate["needs"])
    check = gate["steps"][0]
    assert check["env"]["NEEDS"] == "${{ toJSON(needs) }}"
    needs = {job: {"result": "success"} for job in gate["needs"]}
    needs["integration"]["result"] = result
    proc = subprocess.run([sys.executable, "-I", "-c", check["run"]], env={"NEEDS": json.dumps(needs)})
    assert (proc.returncode == 0) == (result == "success")
