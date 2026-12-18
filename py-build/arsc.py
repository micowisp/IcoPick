# -*- coding: utf-8 -*-
"""
arsc.py  -  极简 Android resources.arsc 解析器（零第三方依赖）

为什么需要它：APK 经过资源混淆（R8 keepresources=false、apkprotect 等）后，
res/ 下的文件名会变成 `res/0c.png` 这类随机串，靠“文件名里有没有 launcher”
的启发式完全失效。唯一可靠的入口是 AndroidManifest.xml 里的 android:icon
资源 ID，再去 resources.arsc 里查这个 ID 对应的真实文件与全部 density 变体。

覆盖点：
  * 全局字符串池（UTF-8 / UTF-16 两种编码）
  * 包 / 类型 / 条目，含 aapt2 的 sparse（0x01）与 offset16（0x02）紧凑编码
  * 配置（ResTable_config）里的 density / locale / sdk
  * 简单值（文件路径、颜色、引用）与复杂值（adaptive-icon 这类 map 条目）
对外主要暴露：ArscTable.parse(data) -> ArscTable
"""
from __future__ import annotations

import struct

NO_ENTRY = 0xFFFFFFFF
EMPTY_OFFSET16 = 0xFFFF

TYPE_REFERENCE = 0x01
TYPE_STRING = 0x03
TYPE_INT_DEC = 0x10
TYPE_INT_HEX = 0x11
TYPE_INT_BOOLEAN = 0x12
TYPE_COLOR_ARGB8 = 0x1C
TYPE_COLOR_RGB8 = 0x1D
TYPE_COLOR_ARGB4 = 0x1E
TYPE_COLOR_RGB4 = 0x1F
COLOR_TYPES = (TYPE_COLOR_ARGB8, TYPE_COLOR_RGB8, TYPE_COLOR_ARGB4, TYPE_COLOR_RGB4)

FLAG_COMPLEX = 0x0001
TYPE_FLAG_SPARSE = 0x01
TYPE_FLAG_OFFSET16 = 0x02

DENSITY_ANY = 0x0000
DENSITY_NODPI = 0xFFFF
DENSITY_ANYDpi = 0xFFFE


class ResValue:
    """一个 Res_value：类型 + 原始 32 位数据。"""

    __slots__ = ("type", "data")

    def __init__(self, vtype: int, data: int):
        self.type = vtype
        self.data = data

    def __repr__(self) -> str:  # pragma: no cover
        return f"<ResValue 0x{self.type:02x}:0x{self.data:08x}>"


class ResEntry:
    """某资源 ID 在某个配置下的一条条目。"""

    __slots__ = ("config", "complex", "value", "maps", "name")

    def __init__(self, config, complex_, value, maps, name):
        self.config = config
        self.complex = complex_          # True: 复杂条目（自适应图标 / style 等）
        self.value = value              # ResValue，复杂条目时为 None
        self.maps = maps                # [(name_id, ResValue)]，简单条目时为 None
        self.name = name                # 条目名（如 ic_launcher）

    @property
    def density(self) -> int:
        return self.config.get("density", 0) if self.config else 0

    @property
    def is_anydpi(self) -> bool:
        return self.density in (DENSITY_ANY, DENSITY_ANYDpi, DENSITY_NODPI)

    def __repr__(self) -> str:  # pragma: no cover
        return f"<ResEntry {self.name} dpi={self.density} complex={self.complex}>"


class ArscPackage:
    __slots__ = ("id", "name", "type_names", "key_names", "entries", "by_name")

    def __init__(self, pid: int, name: str):
        self.id = pid
        self.name = name
        self.type_names = []            # type_id(1 起) -> 类型名（mipmap / drawable …）
        self.key_names = []             # key 索引 -> 条目名
        self.entries = {}               # (type_id, entry_id) -> [ResEntry]
        self.by_name = {}               # (type_name, entry_name) -> (type_id, entry_id)

    def type_name(self, type_id: int) -> str:
        idx = type_id - 1
        return self.type_names[idx] if 0 <= idx < len(self.type_names) else ""

    def label(self, type_id: int, entry_id: int) -> str:
        """还原 `mipmap/ic_launcher` 这种可读名。"""
        tname = self.type_name(type_id)
        metas = self.entries.get((type_id, entry_id)) or []
        ename = metas[0].name if metas else ""
        return f"{tname}/{ename}" if tname else ename


# --------------------------------------------------------------------------- #
# 底层结构
# --------------------------------------------------------------------------- #
def _len8(data, p):
    n = data[p]
    if n & 0x80:
        return ((n & 0x7F) << 8) | data[p + 1], p + 2
    return n, p + 1


def _len16(data, p):
    n = struct.unpack_from("<H", data, p)[0]
    if n & 0x8000:
        return ((n & 0x7FFF) << 16) | struct.unpack_from("<H", data, p + 2)[0], p + 4
    return n, p + 2


def parse_string_pool(data: bytes, start: int):
    """解析 RES_STRING_POOL_TYPE，返回字符串列表。"""
    try:
        ctype, hsize, _csize = struct.unpack_from("<HHI", data, start)
    except Exception:
        return []
    if ctype != 0x0001:
        return []
    try:
        count, _styles, flags, str_start, _sty_start = struct.unpack_from(
            "<IIIII", data, start + 8)
        offs = struct.unpack_from(f"<{count}I", data, start + hsize)
    except Exception:
        return []
    utf8 = bool(flags & 0x100)
    base = start + str_start
    out = []
    for rel in offs:
        p = base + rel
        try:
            if utf8:
                _chars, p = _len8(data, p)
                blen, p = _len8(data, p)
                s = data[p:p + blen].decode("utf-8", "ignore")
            else:
                chars, p = _len16(data, p)
                s = data[p:p + chars * 2].decode("utf-16-le", "ignore")
        except Exception:
            s = ""
        out.append(s.rstrip("\x00"))
    return out


def parse_config(data: bytes, off: int) -> dict:
    """解析 ResTable_config，只保留判断“哪张图更好”需要的字段。"""
    cfg = {"size": 0, "density": DENSITY_ANY, "locale": "", "sdk": 0}
    try:
        cfg["size"] = struct.unpack_from("<I", data, off)[0]
    except Exception:
        return cfg
    size = cfg["size"]
    try:
        if size >= 12:
            lang = data[off + 8:off + 10]
            country = data[off + 10:off + 12]
            if lang and lang[0]:
                cfg["locale"] = (lang.decode("ascii", "ignore").strip("\x00")
                                 + ("-" + country.decode("ascii", "ignore").strip("\x00")
                                    if country and country[0] else ""))
        if size >= 16:
            cfg["density"] = struct.unpack_from("<H", data, off + 14)[0]
        if size >= 26:
            cfg["sdk"] = struct.unpack_from("<H", data, off + 24)[0]
    except Exception:
        pass
    return cfg


class ArscTable:
    """resources.arsc 的只读视图。"""

    def __init__(self):
        self.strings = []
        self.packages = {}              # pkg_id -> ArscPackage

    # ---- 构建 ----
    @classmethod
    def parse(cls, data: bytes) -> "ArscTable":
        table = cls()
        if len(data) < 12:
            raise ValueError("resources.arsc 太短")
        ctype, hsize, csize = struct.unpack_from("<HHI", data, 0)
        if ctype != 0x0002:
            raise ValueError("不是 resources.arsc")
        limit = min(csize or len(data), len(data))

        pos = hsize
        table.strings = parse_string_pool(data, pos)
        if table.strings:
            pos += struct.unpack_from("<I", data, pos + 4)[0]

        while pos + 8 <= limit:
            try:
                ctype, chsize, chunk = struct.unpack_from("<HHI", data, pos)
            except Exception:
                break
            if chunk < 8:
                break
            if ctype == 0x0200:
                try:
                    _parse_package(table, data, pos, chsize, chunk)
                except Exception:
                    pass
            pos += chunk
        return table

    # ---- 查询 ----
    def pkg(self, rid: int) -> ArscPackage | None:
        return self.packages.get((rid >> 24) & 0xFF)

    def entries(self, rid: int):
        pkg = self.pkg(rid)
        if pkg is None:
            return []
        return pkg.entries.get((((rid >> 16) & 0xFF), (rid & 0xFFFF)), [])

    def label(self, rid: int) -> str:
        pkg = self.pkg(rid)
        if pkg is None:
            return f"0x{rid:08x}"
        name = pkg.label((rid >> 16) & 0xFF, rid & 0xFFFF)
        return name or f"0x{rid:08x}"

    def name_of(self, rid: int) -> str:
        metas = self.entries(rid)
        return metas[0].name if metas else ""

    def find_by_name(self, name: str, prefer=("mipmap", "drawable", "mipmap-anydpi")):
        """按条目名查资源 ID（android:icon="ic_launcher" 这种非 ID 写法）。"""
        target = (name or "").strip().lower()
        if not target:
            return 0
        hits = []
        for pkg in self.packages.values():
            for (tname, ename), key in pkg.by_name.items():
                if ename.lower() != target:
                    continue
                prio = 3
                for i, p in enumerate(prefer):
                    if tname.lower().startswith(p):
                        prio = i
                        break
                hits.append((prio, pkg.id, key))
        if not hits:
            return 0
        hits.sort()
        _prio, pid, (tid, eid) = hits[0]
        return (pid << 24) | (tid << 16) | eid

    def string(self, idx: int) -> str:
        if 0 <= idx < len(self.strings):
            return self.strings[idx]
        return ""

    def text_of(self, value: ResValue) -> str:
        if value is None:
            return ""
        if value.type == TYPE_STRING:
            return self.string(value.data)
        if value.type in (TYPE_INT_DEC, TYPE_INT_HEX):
            return str(value.data)
        return ""

    def color_of(self, value: ResValue):
        """把颜色类型转成 (r, g, b)。"""
        if value is None or value.type not in COLOR_TYPES:
            return None
        raw = value.data
        if value.type == TYPE_COLOR_ARGB8:
            return ((raw >> 16) & 0xFF, (raw >> 8) & 0xFF, raw & 0xFF)
        if value.type == TYPE_COLOR_RGB8:
            return ((raw >> 16) & 0xFF, (raw >> 8) & 0xFF, raw & 0xFF)
        if value.type == TYPE_COLOR_ARGB4:
            r = ((raw >> 8) & 0xF) * 17
            g = ((raw >> 4) & 0xF) * 17
            b = (raw & 0xF) * 17
            return (r, g, b)
        if value.type == TYPE_COLOR_RGB4:
            r = ((raw >> 8) & 0xF) * 17
            g = ((raw >> 4) & 0xF) * 17
            b = (raw & 0xF) * 17
            return (r, g, b)
        return None


def _salvage_pools(pkg: ArscPackage, data: bytes, pos: int, end: int):
    """包头字符串池偏移被清零时，按标准顺序（typeStrings → keyStrings）捡回。"""
    found = []
    while pos + 8 <= end and len(found) < 2:
        try:
            ctype, _hsize, chunk = struct.unpack_from("<HHI", data, pos)
        except Exception:
            break
        if chunk < 8:
            break
        if ctype == 0x0001:
            found.append(pos)
        elif found:
            break
        pos += chunk
    if found:
        pkg.type_names = parse_string_pool(data, found[0])
    if len(found) > 1:
        pkg.key_names = parse_string_pool(data, found[1])


def _parse_package(table: ArscTable, data: bytes, start: int, hsize: int, size: int):
    pid = struct.unpack_from("<I", data, start + 8)[0]
    name = data[start + 12:start + 12 + 256].decode("utf-16-le", "ignore").split("\x00")[0]
    pkg = ArscPackage(pid, name)
    if hsize >= 156:
        tstr, _lt, kstr, _lk = struct.unpack_from("<IIII", data, start + 140)
        if tstr:
            pkg.type_names = parse_string_pool(data, start + tstr)
        if kstr:
            pkg.key_names = parse_string_pool(data, start + kstr)
    if not pkg.type_names and not pkg.key_names:
        # 混淆器（apkprotect 等）常把包头的 typeStrings / keyStrings 偏移清零，
        # 但两个字符串池仍按标准顺序紧跟在包头之后，这里按顺序兜底捡回来。
        _salvage_pools(pkg, data, start + hsize, min(start + size, len(data)))

    pos = start + hsize
    end = min(start + size, len(data))
    while pos + 8 <= end:
        try:
            ctype, chsize, chunk = struct.unpack_from("<HHI", data, pos)
        except Exception:
            break
        if chunk < 8:
            break
        if ctype == 0x0201:                     # RES_TABLE_TYPE
            try:
                _parse_type(pkg, data, pos, chsize, chunk)
            except Exception:
                pass
        pos += chunk
    _refresh_name_index(pkg)
    table.packages[pkg.id] = pkg


def _parse_type(pkg: ArscPackage, data: bytes, start: int, hsize: int, size: int):
    type_id = data[start + 8]
    flags = data[start + 9]
    entry_count, entries_start = struct.unpack_from("<II", data, start + 12)
    cfg = parse_config(data, start + 20)
    offsets_at = start + hsize
    entries_at = start + entries_start
    chunk_end = min(start + size, len(data))

    pairs = []
    try:
        if flags & TYPE_FLAG_SPARSE:
            for i in range(entry_count):
                idx, off = struct.unpack_from("<HH", data, offsets_at + 4 * i)
                pairs.append((idx, off * 4))
        elif flags & TYPE_FLAG_OFFSET16:
            for i in range(entry_count):
                off = struct.unpack_from("<H", data, offsets_at + 2 * i)[0]
                pairs.append((i, None if off == EMPTY_OFFSET16 else off * 4))
        else:
            for i in range(entry_count):
                off = struct.unpack_from("<I", data, offsets_at + 4 * i)[0]
                pairs.append((i, None if off == NO_ENTRY else off))
    except Exception:
        return

    for entry_id, off in pairs:
        if off is None:
            continue
        p = entries_at + off
        if p + 8 > chunk_end:
            continue
        try:
            _esize, eflags, key = struct.unpack_from("<HHI", data, p)
        except Exception:
            continue
        entry_name = pkg.key_names[key] if 0 <= key < len(pkg.key_names) else ""

        if eflags & FLAG_COMPLEX:
            try:
                _parent, count = struct.unpack_from("<II", data, p + 8)
            except Exception:
                continue
            maps = []
            q = p + 16
            for _ in range(count):
                if q + 12 > chunk_end:
                    break
                mname = struct.unpack_from("<I", data, q)[0]
                vtype = data[q + 7]
                vdata = struct.unpack_from("<I", data, q + 8)[0]
                maps.append((mname, ResValue(vtype, vdata)))
                q += 12
            entry = ResEntry(cfg, True, None, maps, entry_name)
        else:
            if p + 16 > chunk_end:
                continue
            vtype = data[p + 11]
            vdata = struct.unpack_from("<I", data, p + 12)[0]
            entry = ResEntry(cfg, False, ResValue(vtype, vdata), None, entry_name)

        pkg.entries.setdefault((type_id, entry_id), []).append(entry)


def _refresh_name_index(pkg: ArscPackage):
    """把 (类型名, 条目名) 映射到 (type_id, entry_id)，供 android:icon="名字" 查询。"""
    for (tid, eid), metas in pkg.entries.items():
        if not metas or not metas[0].name:
            continue
        tname = pkg.type_name(tid)
        key = (tname, metas[0].name)
        if key not in pkg.by_name:
            pkg.by_name[key] = (tid, eid)


if __name__ == "__main__":  # 手工自测：python arsc.py <apk> [资源名或 0xID]
    import sys
    import zipfile
    from collections import Counter

    target = sys.argv[1]
    with zipfile.ZipFile(target) as zf:
        table = ArscTable.parse(zf.read("resources.arsc"))
    print(f"packages={len(table.packages)} strings={len(table.strings)}")
    for pkg in table.packages.values():
        print(f"pkg {pkg.id} {pkg.name} types={len(pkg.type_names)} "
              f"keys={len(pkg.key_names)} entries={len(pkg.entries)}")
        print("types:", Counter(pkg.type_name(t) for t, _e in pkg.entries))
    if len(sys.argv) > 2:
        raw = sys.argv[2]
        rid = int(raw, 16) if raw.startswith("0x") else table.find_by_name(raw)
        print("rid:", hex(rid), table.label(rid))
        for e in table.entries(rid):
            print("  ", e.config, "complex" if e.complex else table.text_of(e.value))
