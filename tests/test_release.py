import re
import subprocess
from pathlib import Path

import pytest
import yaml


ROOT = Path(__file__).resolve().parents[1]
SHA = "a" * 40


@pytest.fixture
def release():
    return yaml.safe_load((ROOT / ".github/workflows/release.yml").read_text(encoding="utf-8"))


def test_release_requires_a_new_tag_and_same_commit_ci(release):
    assert release["on"] == {"push": {"tags": ["v*"]}}
    assert release["permissions"] == {"contents": "read"}
    jobs = release["jobs"]
    assert "github.event.created" in jobs["validate"]["if"]
    checkout = jobs["validate"]["steps"][0]
    assert re.fullmatch("actions/checkout@[a-f0-9]{40}", checkout["uses"])
    assert checkout["with"] == {"fetch-depth": 0, "persist-credentials": False}
    assert jobs["ci"] == {"needs": "validate", "uses": "./.github/workflows/ci.yml"}
    publish = jobs["publish"]
    assert publish["needs"] == "ci" and "if" not in publish
    assert publish["permissions"] == {"packages": "write"}
    assert len([step for step in publish["steps"] if "uses" in step]) == 1
    download = publish["steps"][0]
    assert re.fullmatch("actions/download-artifact@[a-f0-9]{40}", download["uses"])
    assert download["with"] == {"name": "tested-images", "path": "${{ runner.temp }}"}


def test_publish_serializes_only_repeated_runs_of_the_same_tag(release):
    assert "concurrency" not in release
    assert release["jobs"]["publish"]["concurrency"] == {
        "group": "ghcr-release-${{ github.ref }}",
        "cancel-in-progress": False,
    }


@pytest.mark.parametrize("tag,merged,allowed", [
    ("v1.20.0", True, True), ("v1.20.0", False, False), ("v1.2", True, False),
    ("v01.2.3", True, False), ("v1.2.3-rc1", True, False), ("v1.2.3;exit", True, False),
])
def test_tag_validation(release, tag, merged, allowed):
    script = release["jobs"]["validate"]["steps"][-1]["run"]
    assert "${{" not in script
    fake_git = 'git() { [[ "$*" == "merge-base --is-ancestor $GITHUB_SHA refs/remotes/origin/master" && $MERGED == yes ]]; }\n'
    result = subprocess.run(["bash", "-ec", fake_git + script], env={
        "GITHUB_SHA": SHA, "GITHUB_REF_NAME": tag, "MERGED": "yes" if merged else "no",
    })
    assert (result.returncode == 0) is allowed


@pytest.mark.parametrize("agent_revision", [SHA, "b" * 40])
def test_publish_uses_verified_images_and_ephemeral_credentials(release, tmp_path, agent_revision):
    _, verify, push = release["jobs"]["publish"]["steps"]
    assert "docker load" in verify["run"] and "turboblog-images.tar" in verify["run"]
    assert "org.opencontainers.image.revision" in verify["run"] and "$GITHUB_SHA" in verify["run"]
    assert "docker build" not in str(release) and ":latest" not in str(release)
    assert push["env"]["GH_TOKEN"] == "${{ secrets.GITHUB_TOKEN }}"
    fake_docker = '''
docker() {
  echo "$*" >> "$RUNNER_TEMP/calls"
  case "$1" in
    image) if [[ ${!#} == turboblog-agent:* ]]; then echo "$AGENT_REVISION"; else echo "$GITHUB_SHA"; fi ;;
    login) [[ $* == *--password-stdin* && $(cat) == fake-token ]] ;;
    push) echo "$2: digest: sha256:$GITHUB_SHA${GITHUB_SHA:0:24} size: 123" ;;
    load|logout|tag) ;;
    *) return 1 ;;
  esac
}
'''
    summary = tmp_path / "summary"
    result = subprocess.run(["bash", "-ec", fake_docker + verify["run"] + "\n" + push["run"]], env={
        "GITHUB_REPOSITORY": "Owner/Turboblog", "GITHUB_SHA": SHA, "AGENT_REVISION": agent_revision,
        "GITHUB_REF_NAME": "v1.2.3", "GITHUB_ACTOR": "owner", "GH_TOKEN": "fake-token",
        "RUNNER_TEMP": str(tmp_path), "GITHUB_STEP_SUMMARY": str(summary),
    })
    calls = (tmp_path / "calls").read_text().splitlines()
    if agent_revision != SHA:
        assert result.returncode != 0
        assert not any(c.startswith(("login ", "push ")) for c in calls)
        return
    assert result.returncode == 0
    for image in ("turboblog", "turboblog-agent"):
        target = f"ghcr.io/owner/{image}"
        for tag in ("v1.2.3", f"sha-{SHA}"):
            assert f"tag {image}:{SHA} {target}:{tag}" in calls
            assert f"push {target}:{tag}" in calls
        assert f"{target}@sha256:{'a' * 64}" in summary.read_text()


@pytest.mark.parametrize("event,ref,healthy,save", [
    ("push", "refs/heads/master", True, False), ("workflow_dispatch", "refs/tags/v1.2.3", True, False),
    ("push", "refs/tags/v1.2.3", True, True), ("push", "refs/tags/v1.2.3", False, False),
])
def test_image_smoke_and_export(event, ref, healthy, save, tmp_path):
    # No Docker daemon, external network or repository credentials are needed here.
    stubs = '''
docker() {
  echo "$*" >> "$RUNNER_TEMP/calls"
  case "$1" in
    run) echo "${!#}" ;;
    port) echo 127.0.0.1:32100 ;;
    build|rm|save|logs) ;;
    *) return 1 ;;
  esac
}
curl() {
  echo "${!#}" >> "$RUNNER_TEMP/calls"
  case "${!#}" in
    */api/health) echo '{"ok":true}' ;;
    */health) echo "{\\"ok\\":$HEALTHY}" ;;
    */) echo '<div id="app"></div>' ;;
    *) return 1 ;;
  esac
}
'''
    result = subprocess.run(["bash", "-c", stubs + "source scripts/ci-images.sh"], cwd=ROOT, env={
        "GITHUB_EVENT_NAME": event, "GITHUB_REF": ref, "GITHUB_SHA": SHA,
        "GITHUB_REPOSITORY": "Owner/Turboblog", "RUNNER_TEMP": str(tmp_path), "HEALTHY": str(healthy).lower(),
    })
    assert (result.returncode == 0) is healthy
    calls = (tmp_path / "calls").read_text().splitlines()
    builds = [c for c in calls if c.startswith("build ")]
    assert [c.split()[-1] for c in builds] == [".", "./agent"]
    for build in builds:
        assert f"org.opencontainers.image.revision={SHA}" in build
        assert "org.opencontainers.image.source=https://github.com/Owner/Turboblog" in build
    for port in (8080, 8090):
        assert any(f"127.0.0.1::{port}" in c for c in calls)
    for endpoint in ("/api/health", "/", "/health"):
        assert "http://127.0.0.1:32100" + endpoint in calls
    assert len([c for c in calls if c.startswith("rm ")]) == 2
    exports = [c for c in calls if c.startswith("save ")]
    assert len(exports) == int(save)
    if save:
        assert f"{tmp_path}/turboblog-images.tar" in exports[0]
        assert f"turboblog:{SHA}" in exports[0] and f"turboblog-agent:{SHA}" in exports[0]
