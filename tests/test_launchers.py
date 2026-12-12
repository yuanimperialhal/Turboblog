"""Check launcher wiring without running installers or opening a database."""

import os
from pathlib import Path
import shutil
import subprocess


ROOT = Path(__file__).resolve().parents[1]


def read(path):
    return (ROOT / path).read_text(encoding="utf-8-sig")


def test_windows_entry_uses_its_own_location_and_shared_launcher():
    batch = read("scripts/Windows/start.bat").lower()
    wrapper = read("scripts/Windows/start.ps1").lower()
    assert "%~dp0" in batch and "start.ps1" in batch and "%*" in batch
    assert "$psscriptroot" in wrapper
    assert wrapper.index("bootstrap.ps1") < wrapper.index("launch.mjs")
    assert (ROOT / "scripts/bootstrap.ps1").is_file()


def test_linux_desktop_runs_bash_in_a_terminal_from_its_own_location():
    desktop = read("scripts/Linux/Turbo Blog.desktop").splitlines()
    assert "[Desktop Entry]" in desktop and "Type=Application" in desktop
    assert "Terminal=true" in desktop
    command = next(line for line in desktop if line.startswith("Exec="))
    assert "bash" in command and "start.sh" in command and "%k" in command.split()
    wrapper = read("scripts/Linux/start.sh")
    assert wrapper.startswith("#!") and "bash" in wrapper.splitlines()[0]
    assert wrapper.index("bootstrap.sh") < wrapper.index("launch.mjs")
    assert 'launch.mjs "$@"' in wrapper
    assert (ROOT / "scripts/bootstrap.sh").is_file()


def test_launch_instructions_link_to_existing_files():
    readme = read("README.md")
    for name in ("Windows/start.bat", "Linux/start.sh", "Linux/Turbo Blog.desktop"):
        path = f"scripts/{name}"
        assert path in readme
        assert (ROOT / path).is_file()
    for term in ("/editor", "--no-browser", "Ctrl+C", ".turbo/tools", "ADMIN_PASSWORD"):
        assert term in readme


def test_password_reset_entries_run_the_local_command_without_password_arguments():
    batch = read("scripts/Windows/reset-password.bat")
    assert "%~dp0reset-password.ps1" in batch and "%*" not in batch
    desktop = read("scripts/Linux/Reset Password.desktop")
    assert "Terminal=true" in desktop and "%k" in desktop.split()
    assert "reset-password.sh" in desktop and "Reset Password.desktop" in desktop
    for file, bootstrap, pause in (
        ("Windows/reset-password.ps1", "bootstrap.ps1", "Read-Host"),
        ("Linux/reset-password.sh", "bootstrap.sh", "read -r"),
    ):
        wrapper = read("scripts/" + file)
        assert wrapper.index(bootstrap) < wrapper.index("go run -mod=readonly ./cmd/reset-password")
        assert pause in wrapper and "ADMIN_PASSWORD" not in wrapper


def test_password_reset_runs_from_backend_in_an_isolated_copy(tmp_path):
    project = tmp_path / "临时项目 & Blog"
    scripts = project / "scripts"
    (project / "backend").mkdir(parents=True)
    env = {k: os.environ[k] for k in ("PATH", "SystemRoot", "ComSpec", "PATHEXT") if k in os.environ}
    env["ENV_FILE"] = "test.env"
    (project / "backend/test.env").write_text("TEST_ONLY=true\n", encoding="utf-8")
    if os.name == "nt":
        shutil.copytree(ROOT / "scripts/Windows", scripts / "Windows")
        env["TEST_WRAPPER"] = str(scripts / "Windows/reset-password.bat")
        command = r'cmd.exe /d /s /c ""%TEST_WRAPPER%" ignored-argument"'
        (scripts / "bootstrap.ps1").write_text(
            "function go {\n"
            "  if (!(Test-Path -LiteralPath $env:ENV_FILE) -or $env:CGO_ENABLED -ne '0') { throw 'wrong directory or settings' }\n"
            "  Write-Output ($args -join ' ')\n"
            "  $global:LASTEXITCODE = 7\n"
            "}\n", encoding="utf-8")
    else:
        shutil.copytree(ROOT / "scripts/Linux", scripts / "Linux")
        command = ["bash", str(scripts / "Linux/reset-password.sh"), "ignored-argument"]
        (scripts / "bootstrap.sh").write_text(
            'go() { [[ -f $ENV_FILE && $CGO_ENABLED == 0 ]] || return 2; echo "$*"; return 7; }\n',
            encoding="utf-8")
    result = subprocess.run(command, cwd=tmp_path, env=env, stdin=subprocess.DEVNULL,
                            capture_output=True, timeout=20)
    assert result.returncode == 7, result.stderr
    assert result.stdout.strip() == b"run -mod=readonly ./cmd/reset-password"


def test_legacy_go_launchers_and_probe_move_together():
    for path in ("start-blog.bat", "stop-blog.bat", "scripts/check-blog-ports.ps1"):
        assert not (ROOT / path).exists()
    for name in ("start-blog.bat", "stop-blog.bat"):
        assert r"%~dp0..\.." in read("legacy/scripts/" + name)
    assert r"$PSScriptRoot\..\..\backend" in read("legacy/scripts/check-blog-ports.ps1")
