@echo off
setlocal

cd /d "%~dp0" || exit /b 1
powershell -NoProfile -ExecutionPolicy Bypass -File "scripts\check-blog-ports.ps1" || exit /b 1

where uv >nul 2>nul
if not %ERRORLEVEL%==0 (
  echo Cannot find uv. Install uv and run start-django.bat again.
  exit /b 1
)

uv sync --frozen --group legacy
if not %ERRORLEVEL%==0 goto :end

uv run --frozen --group legacy python -m app.db.prepare_django_fallback
if not %ERRORLEVEL%==0 goto :end
uv run --frozen --group legacy python manage.py migrate --noinput --fake-initial
if not %ERRORLEVEL%==0 goto :end
uv run --frozen --group legacy python manage.py runserver 127.0.0.1:5173

:end
endlocal
