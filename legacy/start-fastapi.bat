@echo off
setlocal
cd /d "%~dp0" || exit /b 1
powershell -NoProfile -ExecutionPolicy Bypass -File "scripts\check-blog-ports.ps1" || exit /b 1

where uv >nul 2>nul
if errorlevel 1 (
  echo Cannot find uv. Install uv and run start-fastapi.bat again.
  exit /b 1
)
uv sync --frozen --group dev --group legacy || exit /b 1
uv run --frozen uvicorn app.main:app --host 127.0.0.1 --port 5173
