# -*- coding: utf-8 -*-
"""测量启动耗时：从启动进程到窗口第一次可见"""
import ctypes
import glob
import os
import subprocess
import sys
import tempfile
import time
import zipfile
from ctypes import wintypes

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))


def _default_exe():
    direct = os.path.join(ROOT, "dist", "IcoPick-Portable", "IcoPick-Portable.exe")
    if os.path.exists(direct):
        return direct
    zips = sorted(glob.glob(os.path.join(ROOT, "dist", "IcoPick-Portable-*.zip")))
    if not zips:
        return direct
    global _TMP
    _TMP = tempfile.TemporaryDirectory(prefix="icopick_bench_")
    with zipfile.ZipFile(zips[-1]) as zf:
        zf.extractall(_TMP.name)
    top = os.listdir(_TMP.name)[0]
    return os.path.join(_TMP.name, top, "IcoPick-Portable.exe")


EXE = sys.argv[1] if len(sys.argv) > 1 else _default_exe()
ROUNDS = int(sys.argv[2]) if len(sys.argv) > 2 else 3

u = ctypes.windll.user32


def find_window(timeout=25.0):
    t0 = time.perf_counter()
    while time.perf_counter() - t0 < timeout:
        found = []

        @ctypes.WINFUNCTYPE(wintypes.BOOL, wintypes.HWND, wintypes.LPARAM)
        def cb(h, _l):
            if u.IsWindowVisible(h):
                n = u.GetWindowTextLengthW(h)
                if n:
                    b = ctypes.create_unicode_buffer(n + 1)
                    u.GetWindowTextW(h, b, n + 1)
                    if b.value.startswith("IcoPick") or "图标提取" in b.value:
                        found.append(h)
            return True

        u.EnumWindows(cb, 0)
        if found:
            return time.perf_counter() - t0
        time.sleep(0.02)
    return None


def kill():
    for name in {"IcoPick.exe", "IcoPick-Portable.exe", os.path.basename(EXE)}:
        subprocess.run(["taskkill", "/IM", name, "/F"], capture_output=True)


times = []
for i in range(ROUNDS):
    kill()
    # 等旧窗口彻底消失，否则会误判成"秒开"
    for _ in range(120):
        if find_window(timeout=0.05) is None:
            break
        time.sleep(0.1)
    time.sleep(0.6)
    t_start = time.perf_counter()
    p = subprocess.Popen([EXE])
    dt = find_window()
    if dt is None:
        print(f"round {i+1}: 未检测到窗口")
        continue
    total = time.perf_counter() - t_start
    times.append(total)
    print(f"round {i+1}: {total*1000:.0f} ms")
    kill()
    try:
        p.wait(timeout=5)
    except Exception:
        pass

if times:
    print(f"平均 {sum(times)/len(times)*1000:.0f} ms  最小 {min(times)*1000:.0f} ms")
