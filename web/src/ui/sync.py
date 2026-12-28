#!/usr/bin/env python3
"""Copy the common look (ui/src) into a program: sync.py <directory>   (for example ../repos/words-editor/web/src/ui)

Change the look only here, never in a copy. The file VERSION holds the checksum of the copy; the CI of a program checks it:
  sync.py --check <directory>   (the script is part of the copy)
"""
import hashlib
import pathlib
import shutil
import sys

HERE = pathlib.Path(__file__).resolve().parent


def checksum(folder: pathlib.Path) -> str:
    h = hashlib.sha256()
    for f in sorted(folder.glob("*.ts*")):
        h.update(f"{f.name}\0".encode() + f.read_bytes() + b"\0")
    return h.hexdigest()[:16]


def main() -> None:
    if len(sys.argv) == 3 and sys.argv[1] == "--check":
        folder = pathlib.Path(sys.argv[2])
        if checksum(folder) != (folder / "VERSION").read_text().strip():
            raise SystemExit("the common look was changed in the copy: change it in games-deploy/ui and copy it again")
        print("the copy is unchanged")
        return
    if len(sys.argv) != 2 or not (HERE / "src/theme.ts").exists():
        raise SystemExit(__doc__)
    folder = pathlib.Path(sys.argv[1])
    folder.mkdir(parents=True, exist_ok=True)
    for old in folder.glob("*.ts*"):
        old.unlink()
    for f in (HERE / "src").glob("*.ts*"):
        shutil.copy(f, folder)
    shutil.copy(__file__, folder)
    (folder / "VERSION").write_text(checksum(folder) + "\n")
    print(folder, checksum(folder))


if __name__ == "__main__":
    main()
