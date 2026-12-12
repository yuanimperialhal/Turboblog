import os
import socket
import subprocess
import sys
import time
from pathlib import Path

import httpx


def test_real_uvicorn_process_serves_health_and_docs(isolated_environment):
    with socket.socket() as probe:
        probe.bind(("127.0.0.1", 0))
        port = probe.getsockname()[1]

    environment = os.environ.copy()
    environment["SQLITE_FILE"] = str(isolated_environment["sqlite_file"])
    environment["UPLOAD_DIR"] = str(isolated_environment["upload_dir"])
    environment["ADMIN_TOKEN"] = "uvicorn-test-token"
    process = subprocess.Popen(
        [
            sys.executable,
            "-m",
            "uvicorn",
            "app.main:app",
            "--host",
            "127.0.0.1",
            "--port",
            str(port),
        ],
        cwd=Path(__file__).resolve().parents[1],
        env=environment,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
    )
    try:
        deadline = time.monotonic() + 15
        last_error = None
        while time.monotonic() < deadline:
            if process.poll() is not None:
                break
            try:
                health = httpx.get(f"http://127.0.0.1:{port}/api/health", timeout=1)
                docs = httpx.get(f"http://127.0.0.1:{port}/docs", timeout=1)
                if health.status_code == 200 and docs.status_code == 200:
                    assert health.json()["ok"] is True
                    return
            except httpx.HTTPError as error:
                last_error = error
            time.sleep(0.1)
        stdout, stderr = process.communicate(timeout=2)
        raise AssertionError(
            f"Uvicorn did not become ready: {last_error}\nstdout={stdout}\nstderr={stderr}"
        )
    finally:
        if process.poll() is None:
            process.terminate()
            try:
                process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait(timeout=5)
