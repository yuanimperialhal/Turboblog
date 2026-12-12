@echo off
setlocal DisableDelayedExpansion

cd /d "%~dp0..\.." || exit /b 1
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0check-blog-ports.ps1" || exit /b 1

where go.exe >nul 2>nul
if errorlevel 1 if exist ".codex_tmp\go\bin\go.exe" (
  set "PATH=%CD%\.codex_tmp\go\bin;%PATH%"
  set "GOCACHE=%CD%\.codex_tmp\gocache"
  set "GOPATH=%CD%\.codex_tmp\gopath"
)
where go.exe >nul 2>nul
if errorlevel 1 (
  echo Install Go 1.26 and run start-blog.bat again.
  exit /b 1
)
where npm.cmd >nul 2>nul
if errorlevel 1 (
  echo Install Node.js 22.12+ and run start-blog.bat again.
  exit /b 1
)
pushd frontend || exit /b 1
call npm ci || exit /b 1
call npm run build || exit /b 1
popd
cd backend || exit /b 1
set "CGO_ENABLED=0"
go build -o bin\turbo-blog.exe ./cmd/server || exit /b 1
echo Starting Turbo Blog (default port 8080). Press Ctrl+C to stop.
bin\turbo-blog.exe
