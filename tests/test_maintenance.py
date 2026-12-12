import re
from pathlib import Path

import yaml


ROOT = Path(__file__).resolve().parents[1]


def test_weekly_updates_cover_all_live_manifests():
    config = yaml.safe_load((ROOT / ".github/dependabot.yml").read_text(encoding="utf-8"))
    assert config["version"] == 2
    targets = set()
    for entry in config["updates"]:
        assert entry["schedule"]["interval"] == "weekly"
        for directory in entry.get("directories", [entry.get("directory")]):
            target = entry["package-ecosystem"], directory
            assert target not in targets
            targets.add(target)
    assert targets == {
        ("github-actions", "/"), ("gomod", "/backend"),
        ("npm", "/frontend"), ("npm", "/agent"),
        ("docker", "/"), ("docker", "/agent"),
    }


def test_security_reviews_only_pr_diffs_and_audits_locked_production_dependencies():
    source = (ROOT / ".github/workflows/security.yml").read_text(encoding="utf-8")
    workflow = yaml.load(source, Loader=yaml.BaseLoader)
    assert set(workflow["on"]) == {"pull_request", "schedule", "workflow_dispatch"}
    assert workflow["permissions"] == {"contents": "read"}
    jobs = workflow["jobs"]
    for job in jobs.values():
        assert "permissions" not in job and "continue-on-error" not in job
        for step in job["steps"]:
            if "uses" in step:
                assert re.fullmatch(r"actions/[\w-]+@[0-9a-f]{40}", step["uses"])
            if step.get("uses", "").startswith("actions/checkout@"):
                assert step["with"]["persist-credentials"] == "false"
    assert jobs["review"]["if"] == "github.event_name == 'pull_request'"
    review = next(s for s in jobs["review"]["steps"] if "dependency-review-action@" in s.get("uses", ""))
    assert review["with"]["fail-on-severity"] == "high"
    for name in ("npm", "go"):
        assert jobs[name]["if"] == "github.event_name != 'pull_request'"
    assert set(jobs["npm"]["strategy"]["matrix"]["project"]) == {"frontend", "agent"}
    assert "npm audit --omit=dev --audit-level=high" in source
    assert re.search(r"golang.org/x/vuln/cmd/govulncheck@v\d+\.\d+\.\d+", source)
    assert "govulncheck ./..." in source
