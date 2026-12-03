"""Package built binaries without copying runtime databases or private state."""
import argparse
import hashlib
import pathlib
import shutil
import tarfile
import zipfile

root = pathlib.Path(__file__).resolve().parents[1]
release = root / "release"

def pack(platform, samples):
    target = release / platform
    exe = "openice.exe" if platform == "windows_amd64" else "openice"
    files = [exe, "README.md", "examples/README.md", "docs/plugin-presentation.md", "Interface/plugin.json", "Interface/vm_manager.json",
             "Interface/vm_lookup.json", "Interface/vm_lookup.proto", "Interface/vm_lookup.pb",
             "Interface/README.md", "plugin/provider.zip", "plugin/consumer.zip", "plugin/presentation.zip"]
    for name in files[1:]:
        source = samples / pathlib.Path(name).name if name.startswith("plugin/") else root / name
        dest = target / name
        dest.parent.mkdir(parents=True, exist_ok=True)
        if source.resolve() != dest.resolve(): shutil.copy2(source, dest)
    if platform == "windows_amd64":
        path = release / ("openice-"+platform+".zip")
        with zipfile.ZipFile(path,"w",zipfile.ZIP_DEFLATED,compresslevel=5) as archive:
            for name in files: archive.write(target/name,name)
        with zipfile.ZipFile(path) as archive:
            assert archive.namelist()==files and archive.testzip() is None
    else:
        path = release / ("openice-"+platform+".tar.gz")
        with tarfile.open(path,"w:gz",compresslevel=5) as archive:
            for name in files:
                info = archive.gettarinfo(str(target/name),name)
                info.mode = 0o755 if name==exe else 0o644
                info.uid=info.gid=0
                info.uname=info.gname=""
                with (target/name).open("rb") as f: archive.addfile(info,f)
        with tarfile.open(path) as archive:
            assert archive.getnames()==files and archive.getmember(exe).mode==0o755
            for name in files:
                with archive.extractfile(name) as member, (target/name).open("rb") as source:
                    assert hashlib.file_digest(member,"sha256").digest()==hashlib.file_digest(source,"sha256").digest()
    with path.open("rb") as f: digest=hashlib.file_digest(f,"sha256").hexdigest()
    path.with_name(path.name+".sha256").write_text(f"{digest}  {path.name}\n",encoding="ascii")
    print(f"{path.name}: {path.stat().st_size:,} bytes; SHA256 {digest}")

if __name__=="__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("platform",choices=["windows_amd64","linux_amd64"])
    parser.add_argument("--samples",type=pathlib.Path,default=release/"plugin")
    args=parser.parse_args()
    pack(args.platform,args.samples)
