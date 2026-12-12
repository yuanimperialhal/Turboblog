@echo off
setlocal DisableDelayedExpansion

cd /d "%~dp0..\.." || exit /b 1
set "BLOG_EXE=%CD%\backend\bin\turbo-blog.exe"
powershell -NoProfile -Command "$ErrorActionPreference = 'Stop'; $blog = Get-Process -Name turbo-blog -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $env:BLOG_EXE }; if ($blog) { $blog | Stop-Process; $blog | Wait-Process -Timeout 10; Write-Host 'Turbo Blog stopped.' } else { Write-Host 'No matching Turbo Blog executable found. Use Ctrl+C for development and Python servers.' }"
