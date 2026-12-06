# -*- coding: utf-8 -*-
"""
cfb.py  -  极简 OLE 复合文档（Compound File Binary）读取器，零依赖

MSI / MSIX 之外的 .doc/.xls 等都是这种容器；本项目只用它从 MSI 里把
Icon / Binary 表对应的流取出来，所以只实现「列出流 + 读流」两件事：

    cf = CompoundFile(path)
    for name, size in cf.walk():
        data = cf.read(name)

参考 [MS-CFB]：512 / 4096 字节扇区、FAT / MiniFAT 双链、目录是红黑树。
"""
from __future__ import annotations

import struct

MAGIC = b"\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"

ENDOFCHAIN = 0xFFFFFFFE
FREESECT = 0xFFFFFFFF
FATSECT = 0xFFFFFFFD
DIFSECT = 0xFFFFFFFC

TYPE_STORAGE = 1
TYPE_STREAM = 2
TYPE_ROOT = 5


class CfbError(Exception):
    """容器格式不合法 / 读取失败。"""


class _Entry:
    __slots__ = ("name", "type", "left", "right", "child", "start", "size")

    def __init__(self, name, etype, left, right, child, start, size):
        self.name = name
        self.type = etype
        self.left = left
        self.right = right
        self.child = child
        self.start = start
        self.size = size


class CompoundFile:
    """只读的 OLE 复合文档。"""

    def __init__(self, path: str):
        with open(path, "rb") as fh:
            self.data = fh.read()
        if self.data[:8] != MAGIC:
            raise CfbError("不是 OLE 复合文档")
        if len(self.data) < 512:
            raise CfbError("文件过短")
        (self.major,) = struct.unpack_from("<H", self.data, 26)
        (self.sector_shift,) = struct.unpack_from("<H", self.data, 30)
        (self.mini_shift,) = struct.unpack_from("<H", self.data, 32)
        if self.sector_shift not in (9, 12):
            raise CfbError(f"扇区大小异常：2^{self.sector_shift}")
        self.sector_size = 1 << self.sector_shift
        self.mini_size = 1 << self.mini_shift
        (self.num_fat,) = struct.unpack_from("<I", self.data, 44)
        (self.first_dir,) = struct.unpack_from("<I", self.data, 48)
        (self.mini_cutoff,) = struct.unpack_from("<I", self.data, 56)
        (self.first_minifat,) = struct.unpack_from("<I", self.data, 60)
        (self.num_minifat,) = struct.unpack_from("<I", self.data, 64)
        (self.first_difat,) = struct.unpack_from("<I", self.data, 68)
        (self.num_difat,) = struct.unpack_from("<I", self.data, 72)
        self._fat = self._load_fat()
        self._entries = self._load_dir()
        self._minifat = self._load_minifat()
        self._mini_stream = b""
        if self._entries and self._entries[0].type == TYPE_ROOT:
            root = self._entries[0]
            if root.size and root.start not in (ENDOFCHAIN, FREESECT):
                self._mini_stream = self._read_chain(root.start, root.size)

    # ---- 扇区 ----
    def _sector(self, sid: int) -> bytes:
        off = (sid + 1) * self.sector_size
        if off + self.sector_size > len(self.data):
            return b"\x00" * self.sector_size
        return self.data[off:off + self.sector_size]

    def _read_chain(self, start: int, size: int) -> bytes:
        out = bytearray()
        sid = start
        seen = set()
        while sid not in (ENDOFCHAIN, FREESECT) and sid < len(self._fat):
            if sid in seen:               # 环状 FAT：防死循环
                break
            seen.add(sid)
            out += self._sector(sid)
            sid = self._fat[sid]
            if len(out) >= size:
                break
        return bytes(out[:size])

    def _load_fat(self):
        difat = list(struct.unpack_from("<109I", self.data, 76))
        sid = self.first_difat
        seen = set()
        while sid not in (ENDOFCHAIN, FREESECT) and sid < 0xFFFFFFF0 and sid not in seen:
            seen.add(sid)
            chunk = self._sector(sid)
            per = self.sector_size // 4 - 1
            difat.extend(struct.unpack_from(f"<{per}I", chunk, 0))
            (nxt,) = struct.unpack_from("<I", chunk, per * 4)
            sid = nxt
        fat = []
        for fsid in difat:
            if fsid in (FREESECT, ENDOFCHAIN) or fsid >= 0xFFFFFFF0:
                continue
            chunk = self._sector(fsid)
            fat.extend(struct.unpack_from(f"<{self.sector_size // 4}I", chunk, 0))
        return fat

    def _load_minifat(self):
        out = []
        sid = self.first_minifat
        seen = set()
        while sid not in (ENDOFCHAIN, FREESECT) and sid < len(self._fat) and sid not in seen:
            seen.add(sid)
            chunk = self._sector(sid)
            out.extend(struct.unpack_from(f"<{self.sector_size // 4}I", chunk, 0))
            sid = self._fat[sid]
        return out

    def _load_dir(self):
        raw = self._read_chain(self.first_dir, self.sector_size * 4 * 1024)
        entries = []
        for off in range(0, len(raw) - 127, 128):
            (name_len,) = struct.unpack_from("<H", raw, off + 64)
            etype = raw[off + 66]
            if etype == 0:
                entries.append(None)
                continue
            name = raw[off:off + max(0, name_len - 2)].decode("utf-16-le", "ignore")
            left, right, child = struct.unpack_from("<III", raw, off + 68)
            start, size = struct.unpack_from("<IQ", raw, off + 116)
            if self.major == 3:
                size &= 0xFFFFFFFF           # 3.x 只写低 32 位
            entries.append(_Entry(name, etype, left, right, child, start, size))
        return entries

    # ---- 目录树 ----
    def walk(self):
        """返回 [(路径, 大小)]，只含流（storage 作为路径前缀）。"""
        out = []
        if not self._entries:
            return out
        seen = set()

        def visit(index: int, prefix: str):
            if index in (0xFFFFFFFF, FREESECT) or index >= len(self._entries):
                return
            if index in seen:
                return
            seen.add(index)
            entry = self._entries[index]
            if entry is None:
                return
            path = f"{prefix}{entry.name}"
            if entry.type == TYPE_STREAM:
                out.append((path, entry.size))
            elif entry.type == TYPE_STORAGE:
                visit(entry.child, path + "/")
            visit(entry.left, prefix)
            visit(entry.right, prefix)

        root = self._entries[0]
        if root is not None:
            visit(root.child, "")
        return out

    def read(self, name: str) -> bytes:
        entry = self._find(name)
        if entry is None:
            raise CfbError(f"没有这条流：{name}")
        if entry.type != TYPE_STREAM:
            raise CfbError(f"不是流：{name}")
        if entry.size == 0:
            return b""
        if entry.size < self.mini_cutoff and self._mini_stream:
            return self._read_mini(entry.start, entry.size)
        return self._read_chain(entry.start, entry.size)

    def head(self, name: str, limit: int = 64) -> bytes:
        """只读流的开头若干字节（MSI 里几亿字节的 cabinet 流也能秒读）。"""
        entry = self._find(name)
        if entry is None or entry.type != TYPE_STREAM or entry.size == 0:
            return b""
        want = min(limit, entry.size)
        if entry.size < self.mini_cutoff and self._mini_stream:
            return self._read_mini(entry.start, entry.size)[:want]
        out = bytearray()
        sid = entry.start
        seen = set()
        while sid not in (ENDOFCHAIN, FREESECT) and sid < len(self._fat):
            if sid in seen or len(out) >= want:
                break
            seen.add(sid)
            out += self._sector(sid)
            sid = self._fat[sid]
        return bytes(out[:want])

    def _read_mini(self, start: int, size: int) -> bytes:
        out = bytearray()
        sid = start
        seen = set()
        while sid not in (ENDOFCHAIN, FREESECT) and sid < len(self._minifat):
            if sid in seen:
                break
            seen.add(sid)
            off = sid * self.mini_size
            out += self._mini_stream[off:off + self.mini_size]
            sid = self._minifat[sid]
            if len(out) >= size:
                break
        return bytes(out[:size])

    def _find(self, name: str):
        target = name.replace("\\", "/").lower()
        if not self._entries:
            return None
        found = {}

        def visit(index: int, prefix: str):
            if index in (0xFFFFFFFF, FREESECT) or index >= len(self._entries):
                return
            entry = self._entries[index]
            if entry is None:
                return
            path = f"{prefix}{entry.name}"
            if entry.type == TYPE_STREAM:
                found[path.lower()] = entry
            elif entry.type == TYPE_STORAGE:
                visit(entry.child, path + "/")
            visit(entry.left, prefix)
            visit(entry.right, prefix)

        root = self._entries[0]
        if root is not None:
            visit(root.child, "")
        return found.get(target)


if __name__ == "__main__":  # 自测：python cfb.py <msi/doc>
    import sys

    cf = CompoundFile(sys.argv[1])
    rows = cf.walk()
    print(f"streams={len(rows)}")
    for name, size in rows:
        print(f"  {size:>10d}  {name}")
