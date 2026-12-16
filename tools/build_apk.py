"""Build TangBot Android APK without Gradle (aapt2 + javac + d8 + apksigner)."""
import io
import os
import shutil
import subprocess
import sys
import zipfile

REPO_ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
ROOT = os.environ.get("TANGBOT_ANDROID_ROOT", os.path.join(REPO_ROOT, "android"))
SDK = os.environ.get("ANDROID_SDK_ROOT") or os.environ.get("ANDROID_HOME") or os.path.join(
    os.path.expanduser("~"), "AppData", "Local", "Android", "Sdk")
JDK = os.environ.get("JAVA_HOME", "")
BT = os.path.join(SDK, "build-tools", "34.0.0")
ANDROID_JAR = os.path.join(SDK, "platforms", "android-34", "android.jar")
JAVA = os.path.join(JDK, "bin", "java.exe")
JAVAC = os.path.join(JDK, "bin", "javac.exe")
KEYTOOL = os.path.join(JDK, "bin", "keytool.exe")

OUT = os.path.join(ROOT, "out")
DIST = os.environ.get("TANGBOT_DIST", os.path.join(REPO_ROOT, "dist"))
VENV_PY = sys.executable


def run(args, **kw):
    import re as _re
    shown = " ".join(str(a) for a in args)
    # 别把签名口令打进日志
    shown = _re.sub(r"(--ks-pass|--key-pass)(\s+)pass:\S+", r"\1\2pass:***", shown)
    print("+", shown[:220])
    r = subprocess.run(args, capture_output=True, text=True, **kw)
    if r.returncode != 0:
        print("STDOUT:", r.stdout[-3000:])
        print("STDERR:", r.stderr[-3000:])
        raise SystemExit(f"failed: {args[0]}")
    if r.stdout.strip():
        print(r.stdout[-800:])
    return r


def main():
    # 签名口令必须先给：没有它 apksigner 会在最后一步才报错，前面的编译全白跑
    if not os.environ.get("TANGBOT_KS_PASS", ""):
        raise SystemExit('请先设置签名口令，例如： $env:TANGBOT_KS_PASS="你的口令"')

    os.makedirs(OUT, exist_ok=True)
    os.makedirs(DIST, exist_ok=True)
    res_dir = os.path.join(ROOT, "res", "mipmap-xxxhdpi")
    os.makedirs(res_dir, exist_ok=True)

    # 1) icon：已有 192 图标就直接复用，打包机不一定装了 Pillow
    icon_path = os.path.join(res_dir, "ic_launcher.png")
    if os.path.exists(icon_path):
        print("+ 复用已有图标", icon_path)
    else:
        try:
            from PIL import Image
        except ImportError:
            raise SystemExit("缺少 Pillow，且没有现成图标：" + icon_path)
        src = os.environ.get(
            "TANGBOT_ICON",
            os.path.join(REPO_ROOT, "public", "assets", "brand", "gate-180.png"),
        )
        img = Image.open(src).convert("RGBA").resize((192, 192), Image.LANCZOS)
        img.save(icon_path)

    # 2) aapt2 compile
    compiled = os.path.join(OUT, "compiled")
    shutil.rmtree(compiled, ignore_errors=True)
    os.makedirs(compiled)
    run([os.path.join(BT, "aapt2.exe"), "compile", "-o", compiled,
         os.path.join(res_dir, "ic_launcher.png")])
    flats = [os.path.join(compiled, f) for f in os.listdir(compiled)]

    # 3) aapt2 link（版本号以环境变量为准：aapt2 的 --version-code 会被 manifest 覆盖，先改一份临时 manifest）
    import re
    manifest_src = os.path.join(ROOT, "AndroidManifest.xml")
    manifest = io.open(manifest_src, encoding="utf-8").read()
    code = os.environ.get("TANGBOT_VERSION_CODE", "")
    name = os.environ.get("TANGBOT_VERSION_NAME", "")
    if code:
        manifest = re.sub(r'android:versionCode="\d+"', 'android:versionCode="%s"' % code, manifest, count=1)
    if name:
        manifest = re.sub(r'android:versionName="[^"]*"', 'android:versionName="%s"' % name, manifest, count=1)
    manifest_out = os.path.join(OUT, "AndroidManifest.xml")
    io.open(manifest_out, "w", encoding="utf-8", newline="\n").write(manifest)
    base = os.path.join(OUT, "base.apk")
    if os.path.exists(base):
        os.remove(base)
    run([os.path.join(BT, "aapt2.exe"), "link", "-o", base,
         "-I", ANDROID_JAR,
         "--manifest", manifest_out,
         "--min-sdk-version", "26", "--target-sdk-version", "34",
         "--version-code", os.environ.get("TANGBOT_VERSION_CODE", "2"),
         "--version-name", os.environ.get("TANGBOT_VERSION_NAME", "1.1")] + flats)

    # 4) javac
    classes = os.path.join(OUT, "classes")
    shutil.rmtree(classes, ignore_errors=True)
    os.makedirs(classes)
    java_files = []
    for root, _, files in os.walk(os.path.join(ROOT, "java")):
        java_files += [os.path.join(root, f) for f in files if f.endswith(".java")]
    run([JAVAC, "-source", "8", "-target", "8", "-encoding", "utf-8",
         "-cp", ANDROID_JAR, "-d", classes] + java_files)

    # 5) d8
    dex_out = os.path.join(OUT, "dex")
    shutil.rmtree(dex_out, ignore_errors=True)
    os.makedirs(dex_out)
    class_files = []
    for root, _, files in os.walk(classes):
        class_files += [os.path.join(root, f) for f in files if f.endswith(".class")]
    run([JAVA, "-cp", os.path.join(BT, "lib", "d8.jar"), "com.android.tools.r8.D8",
         "--release", "--lib", ANDROID_JAR, "--min-api", "26",
         "--output", dex_out] + class_files)

    # 6) package into apk
    unsigned = os.path.join(OUT, "unsigned.apk")
    shutil.copy(base, unsigned)
    abis = [a.strip() for a in os.environ.get("TANGBOT_APK_ABIS", "arm64-v8a").split(",") if a.strip()]
    with zipfile.ZipFile(unsigned, "a") as z:
        z.write(os.path.join(dex_out, "classes.dex"), "classes.dex", compress_type=zipfile.ZIP_STORED)
        # extractNativeLibs=false 要求 .so 不压缩且按页对齐，否则安装后加载不了
        for abi in abis:
            lib = os.path.join(ROOT, "app", "src", "main", "jniLibs", abi, "libtangbot.so")
            if not os.path.exists(lib):
                raise SystemExit("缺少 " + abi + " 的 libtangbot.so：" + lib)
            zi = zipfile.ZipInfo("lib/" + abi + "/libtangbot.so")
            zi.compress_type = zipfile.ZIP_STORED
            zi.external_attr = 0o100644 << 16
            with open(lib, "rb") as fh:
                z.writestr(zi, fh.read())

    # 7) zipalign
    aligned = os.path.join(OUT, "aligned.apk")
    run([os.path.join(BT, "zipalign.exe"), "-f", "-p", "4", unsigned, aligned])

    # 8) keystore + sign
    ks = os.path.join(OUT, "tangbot.jks")
    if not os.path.exists(ks):
        # 绝对不能在这里重新生成：新钥匙签出来的包，老用户无法覆盖安装
        raise SystemExit("找不到签名密钥 " + ks + "，换新钥匙会导致老用户必须卸载重装；请先恢复原 jks")
    final = os.path.join(DIST, os.environ.get("TANGBOT_APK_NAME", "TangBot-android.apk"))
    if os.path.exists(final):
        os.remove(final)
    run([os.path.join(BT, "apksigner.bat"), "sign",
         "--ks", ks, "--ks-key-alias", "tangbot",
         "--ks-pass", "pass:" + os.environ.get("TANGBOT_KS_PASS", ""), "--key-pass", "pass:" + os.environ.get("TANGBOT_KS_PASS", ""),
         "--out", final, aligned],
        env={**os.environ, "JAVA_HOME": JDK, "PATH": os.path.join(JDK, "bin") + os.pathsep + os.environ.get("PATH", "")})
    print("APK:", final, os.path.getsize(final), "bytes")


if __name__ == "__main__":
    main()
