#!/usr/bin/env python3
"""Regenerate sample.conclave — the minimal bundle fixture for D3's splice tests.

The layout mirrors a real `incus export` byte-for-byte in *structure* (member
order, modes, ownership, member types) while stubbing the 700 MB rootfs down to
a handful of files. Structural members sit at the same archive positions as in
the real export, which was produced by Incus 7.2 on a `dir` storage pool.

It is deliberately **not** importable by incusd: there is no real OS in the stub
rootfs. It exists so the splice can be tested as pure file manipulation.

Committed alongside the fixture so the blob stays auditable: run
`python3 make-sample.py` from this directory to rebuild it.

Deliberately included because each one can break a naive splice:
  - a symlink and a hardlink in the stub rootfs
  - the `credentials` dir, which carries a host-shifted uid (1000000) while
    every rootfs member uses namespace-relative uid 0
  - restrictive modes on `backup/container` (0100) and `backup.yaml` (0400)
  - multi-file SQLite state (.db plus empty -wal/-shm)
"""

import gzip
import hashlib
import io
import os
import shutil
import sqlite3
import subprocess
import tarfile
import tempfile
from pathlib import Path

OUT = Path(__file__).parent / "sample.conclave"
MTIME = 1785000000  # fixed so regeneration is reproducible
ROOT = "backup/container/rootfs/"

INDEX_YAML = """\
name: sample
backend: dir
pool: default
optimized: false
optimized_header: false
type: container
config:
  container:
    architecture: aarch64
    config:
      image.architecture: arm64
      image.description: Debian trixie arm64 (fixture)
      image.os: Debian
      image.release: trixie
      image.type: squashfs
      volatile.eth0.hwaddr: 10:66:6a:00:00:01
      volatile.idmap.base: "0"
      volatile.last_state.power: STOPPED
      volatile.uuid: 00000000-0000-4000-8000-000000000001
    devices:
      web:
        bind: host
        connect: tcp:127.0.0.1:3000
        listen: tcp:0.0.0.0:8100
        type: proxy
    ephemeral: false
    profiles:
      - default
    stateful: false
    description: ""
    created_at: 2026-07-26T00:00:00Z
    expanded_config:
      image.architecture: arm64
      image.os: Debian
    expanded_devices:
      eth0:
        name: eth0
        network: incusbr0
        type: nic
      root:
        path: /
        pool: default
        type: disk
      web:
        bind: host
        connect: tcp:127.0.0.1:3000
        listen: tcp:0.0.0.0:8100
        type: proxy
    name: sample
    status: Stopped
    status_code: 102
    location: none
    type: container
    project: default
  pool:
    config:
      source: /var/lib/incus/storage-pools/default
    name: default
    driver: dir
    status: Created
  volume:
    config: {}
    name: sample
    type: container
    content_type: filesystem
    project: default
"""

BACKUP_YAML = """\
container:
  architecture: aarch64
  name: sample
  status: Stopped
  type: container
  project: default
pool:
  name: default
  driver: dir
volume:
  name: sample
  type: container
  content_type: filesystem
"""

METADATA_YAML = """\
architecture: arm64
creation_date: 1785000000
properties:
  architecture: arm64
  description: Debian trixie arm64 (fixture)
  os: debian
  release: trixie
templates:
  /etc/hostname:
    when:
      - create
      - copy
    create_only: false
    template: hostname.tpl
    properties: {}
  /etc/hosts:
    when:
      - create
      - copy
    create_only: false
    template: hosts.tpl
    properties: {}
"""

NOTES_PY = '''\
#!/usr/bin/env python3
"""Stand-in for the app under test. Recognisable on sight in a splice diff."""
print("sample app v1")
'''

PRE_EJECT = """\
#!/bin/sh
# manifest state.pre_eject — checkpoint SQLite before capture.
sqlite3 /data/notes.db "PRAGMA wal_checkpoint(TRUNCATE);"
"""

MANIFEST_YAML = """\
name: sample
version: 0.1.0

expose:
  port: 3000
  mode: local

state:
  path: /data
  pre_eject: /app/scripts/pre-eject.sh

limits:
  memory: 256MiB
  cpu: 1

lifecycle:
  autostart: true
  on_crash: restart

retention:
  bundles: 5
"""


def normalize_git_index(index: Path):
    """Zero the volatile stat fields in .git/index so regeneration is byte-stable.

    Git records ctime/mtime/dev/ino per entry, all of which change every run and
    would otherwise make the committed fixture differ on every rebuild. Zeroing
    them only costs git its stat shortcut: it re-hashes the files and still sees
    a clean tree, because the blob SHAs and sizes are left intact.
    """
    data = bytearray(index.read_bytes())
    if data[:4] != b"DIRC":
        raise SystemExit("unexpected git index format")

    off = 12
    for _ in range(int.from_bytes(data[8:12], "big")):
        start = off
        data[off:off + 24] = b"\0" * 24        # ctime, mtime, dev, ino
        data[off + 28:off + 36] = b"\0" * 8    # uid, gid (mode and size stay)
        flags = int.from_bytes(data[off + 60:off + 62], "big")
        off += 64 if flags & 0x4000 else 62
        namelen = flags & 0xFFF
        if namelen < 0xFFF:
            off += namelen
        else:
            while data[off]:
                off += 1
        off += 1
        while (off - start) % 8:
            off += 1

    data[-20:] = hashlib.sha1(bytes(data[:-20])).digest()
    index.write_bytes(bytes(data))


def build_app(tmp: Path) -> Path:
    """A real git repo, so `open` on the fixture yields real history."""
    app = tmp / "app"
    (app / "scripts").mkdir(parents=True)
    (app / "notes.py").write_text(NOTES_PY)
    (app / "scripts" / "pre-eject.sh").write_text(PRE_EJECT)
    (app / "notes.py").chmod(0o755)
    (app / "scripts" / "pre-eject.sh").chmod(0o755)

    env = {
        **os.environ,
        "GIT_AUTHOR_NAME": "conclave",
        "GIT_AUTHOR_EMAIL": "conclave@localhost",
        "GIT_COMMITTER_NAME": "conclave",
        "GIT_COMMITTER_EMAIL": "conclave@localhost",
        "GIT_AUTHOR_DATE": "2026-07-26T00:00:00Z",
        "GIT_COMMITTER_DATE": "2026-07-26T00:00:00Z",
    }
    run = lambda *a: subprocess.run(a, cwd=app, env=env, check=True,
                                    stdout=subprocess.DEVNULL)
    run("git", "init", "-q", "-b", "main")
    run("git", "add", "-A")
    run("git", "commit", "-q", "-m", "sample: initial fixture")
    normalize_git_index(app / ".git" / "index")
    return app


def build_data(tmp: Path) -> Path:
    """Real SQLite state, small enough to reason about in a diff."""
    data = tmp / "data"
    data.mkdir()
    conn = sqlite3.connect(data / "notes.db")
    conn.execute("PRAGMA journal_mode=WAL")
    conn.execute(
        "CREATE TABLE notes (id INTEGER PRIMARY KEY AUTOINCREMENT,"
        " body TEXT NOT NULL, tag TEXT NOT NULL DEFAULT 'untagged',"
        " created_at TEXT NOT NULL)"
    )
    conn.executemany(
        "INSERT INTO notes (body, tag, created_at) VALUES (?, ?, ?)",
        [("first note", "untagged", "2026-07-26T00:00:00+00:00"),
         ("second note", "release", "2026-07-26T00:00:01+00:00")],
    )
    conn.commit()
    conn.execute("PRAGMA wal_checkpoint(TRUNCATE)")
    conn.close()
    # A clean close removes -wal/-shm; the real export retains them because the
    # instance was stopped, not cleanly shut down. Recreate them empty so the
    # fixture exercises multi-file SQLite state.
    (data / "notes.db-wal").write_bytes(b"")
    (data / "notes.db-shm").write_bytes(b"")
    return data


def entry(name, *, mode, uid=0, gid=0, kind=tarfile.REGTYPE, size=0, link=""):
    info = tarfile.TarInfo(name)
    info.mode, info.uid, info.gid, info.mtime = mode, uid, gid, MTIME
    info.type, info.size, info.linkname = kind, size, link
    info.uname = info.gname = "root" if uid == 0 else ""
    return info


def add_file(tar, name, content, mode=0o644):
    data = content.encode() if isinstance(content, str) else content
    tar.addfile(entry(name, mode=mode, size=len(data)), io.BytesIO(data))


def add_tree(tar, prefix, root: Path):
    """Add a real directory, sorted, as tar does — dirs before their contents."""
    tar.addfile(entry(prefix.rstrip("/"), mode=0o755, kind=tarfile.DIRTYPE))
    for path in sorted(root.rglob("*"), key=lambda p: str(p)):
        name = prefix + str(path.relative_to(root))
        if path.is_dir():
            tar.addfile(entry(name, mode=0o755, kind=tarfile.DIRTYPE))
        elif path.is_symlink():
            tar.addfile(entry(name, mode=0o777, kind=tarfile.SYMTYPE,
                              link=os.readlink(path)))
        else:
            data = path.read_bytes()
            mode = 0o755 if path.stat().st_mode & 0o100 else 0o644
            tar.addfile(entry(name, mode=mode, size=len(data)), io.BytesIO(data))


def main():
    tmp = Path(tempfile.mkdtemp())
    try:
        app, data = build_app(tmp), build_data(tmp)

        raw = io.BytesIO()
        with tarfile.open(fileobj=raw, mode="w") as tar:
            add_file(tar, "backup/index.yaml", INDEX_YAML)
            tar.addfile(entry("backup/container", mode=0o100, kind=tarfile.DIRTYPE))
            add_file(tar, "backup/container/backup.yaml", BACKUP_YAML, mode=0o400)
            # host-shifted uid, unlike every rootfs member
            tar.addfile(entry("backup/container/credentials", mode=0o100,
                              uid=1000000, gid=1000000, kind=tarfile.DIRTYPE))
            add_file(tar, "backup/container/metadata.yaml", METADATA_YAML)

            tar.addfile(entry("backup/container/rootfs", mode=0o755,
                              kind=tarfile.DIRTYPE))
            add_tree(tar, ROOT + "app/", app)
            # symlink, as the real rootfs has for /bin
            tar.addfile(entry(ROOT + "bin", mode=0o777, kind=tarfile.SYMTYPE,
                              link="usr/bin"))
            add_tree(tar, ROOT + "data/", data)
            tar.addfile(entry(ROOT + "etc", mode=0o755, kind=tarfile.DIRTYPE))
            tar.addfile(entry(ROOT + "etc/conclave", mode=0o755,
                              kind=tarfile.DIRTYPE))
            add_file(tar, ROOT + "etc/conclave/manifest.yaml", MANIFEST_YAML)
            add_file(tar, ROOT + "etc/hostname", "sample\n")
            tar.addfile(entry(ROOT + "usr", mode=0o755, kind=tarfile.DIRTYPE))
            tar.addfile(entry(ROOT + "usr/bin", mode=0o755, kind=tarfile.DIRTYPE))
            add_file(tar, ROOT + "usr/bin/perl", "#!/bin/true\n", mode=0o755)
            # hardlink to the member above — the real export has two of these
            tar.addfile(entry(ROOT + "usr/bin/perl5.40.1", mode=0o755,
                              kind=tarfile.LNKTYPE, link=ROOT + "usr/bin/perl"))

            tar.addfile(entry("backup/container/templates", mode=0o755,
                              kind=tarfile.DIRTYPE))
            add_file(tar, "backup/container/templates/hostname.tpl",
                     "{{ container.name }}\n")
            add_file(tar, "backup/container/templates/hosts.tpl",
                     "127.0.0.1\tlocalhost\n127.0.1.1\t{{ container.name }}\n")

        # mtime=0 keeps the gzip header out of the diff on regeneration
        with open(OUT, "wb") as fh:
            fh.write(gzip.compress(raw.getvalue(), mtime=0))
        print(f"wrote {OUT} ({OUT.stat().st_size} bytes)")
    finally:
        shutil.rmtree(tmp)


if __name__ == "__main__":
    main()
