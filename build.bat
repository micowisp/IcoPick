@echo off
chcp 936 >/dev/null
title IcoPick 构建
cd /d "%~dp0"

rem ============================================================
rem  构建基线：Windows 10 1903+ / 11（系统预装 .NET Framework 4.8）
rem  工具链：Python 3.10 + PyInstaller 6.x
rem
rem  首次准备（一次即可）：
rem    python -m pip install -r requirements.txt
rem
rem  构建前请关闭正在运行的 IcoPick，避免文件占用导致构建失败。
rem ============================================================

set "PY="
python -c "import sys" >/dev/null 2>/dev/null
if not errorlevel 1 set "PY=python"
if not defined PY (
  py -3 -c "import sys" >/dev/null 2>/dev/null
  if not errorlevel 1 set "PY=py -3"
)
if not defined PY (
  echo [FAIL] 未找到 Python 3，请安装 Python 3.10 并加入 PATH。
  pause
  exit /b 1
)

echo 使用解释器：%PY%
%PY% -m PyInstaller --noconfirm --clean icons.spec

echo.
if exist "dist\IcoPick-*.exe" (echo [OK] dist\IcoPick-*.exe) else (echo [FAIL] 单文件版构建失败)
if exist "dist\IcoPick-Portable-*.zip" (echo [OK] dist\IcoPick-Portable-*.zip) else (echo [FAIL] 绿色免安装版构建失败)
pause
