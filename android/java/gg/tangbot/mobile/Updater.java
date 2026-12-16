package gg.tangbot.mobile;

import android.app.Activity;
import android.app.AlertDialog;
import android.app.ProgressDialog;
import android.content.Intent;
import android.content.pm.PackageInfo;
import android.net.Uri;
import android.os.Build;
import android.provider.Settings;
import android.widget.Toast;

import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileOutputStream;
import java.io.InputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.security.MessageDigest;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;

/** 启动/回到前台时自动检查版本；手动检查时给出提示。发现新版弹窗确认后下载并安装。 */
public final class Updater {
    private static final String VERSION_URL = "https://raw.githubusercontent.com/Arpheis9527/tangbot/main/update/version.json";
    private static final String AUTHORITY = "gg.tangbot.mobile.apk";
    private static final long AUTO_INTERVAL_MS = 6 * 3600 * 1000L;

    private static volatile long lastCheck;
    private static volatile boolean checking;

    private Updater() {}

    public static void check(Activity act) {
        check(act, false);
    }

    public static void check(Activity act, boolean manual) {
        if (act == null || act.isFinishing()) return;
        long now = System.currentTimeMillis();
        if (!manual && now - lastCheck < AUTO_INTERVAL_MS) return;
        if (checking) {
            if (manual) toast(act, "正在检查更新…");
            return;
        }
        checking = true;
        lastCheck = now;
        if (manual) toast(act, "正在检查更新…");
        new Thread(() -> {
            try {
                JSONObject o = new JSONObject(httpGet(VERSION_URL, 8000));
                int remoteCode = o.optInt("versionCode", 0);
                String remoteName = o.optString("versionName", "");
                String url = o.optString("url", "");
                String sha = o.optString("sha256", "");
                String notes = o.optString("notes", "");
                PackageInfo pi = act.getPackageManager().getPackageInfo(act.getPackageName(), 0);
                int localCode = Build.VERSION.SDK_INT >= 28 ? (int) pi.getLongVersionCode() : pi.versionCode;
                String localName = pi.versionName;
                checking = false;
                if (remoteCode <= localCode || url.isEmpty()) {
                    if (manual) toast(act, "当前已是最新版 v" + localName);
                    return;
                }
                act.runOnUiThread(() -> prompt(act, remoteName, notes, url, sha));
            } catch (Exception e) {
                checking = false;
                if (manual) toast(act, "检查更新失败：" + e.getMessage());
            }
        }, "tangbot-update-check").start();
    }

    private static void prompt(Activity act, String name, String notes, String url, String sha) {
        if (act.isFinishing()) return;
        String msg = "发现新版本 v" + name + (notes.isEmpty() ? "" : "\n\n" + notes);
        new AlertDialog.Builder(act)
                .setTitle("TangBot 更新")
                .setMessage(msg)
                .setPositiveButton("下载并安装", (d, w) -> download(act, url, sha))
                .setNegativeButton("稍后", null)
                .show();
    }

    private static void download(Activity act, String url, String sha) {
        ProgressDialog pd = new ProgressDialog(act);
        pd.setMessage("正在下载新版本…");
        pd.setCancelable(false);
        pd.show();
        new Thread(() -> {
            File out = new File(act.getCacheDir(), "tangbot-update.apk");
            String err = null;
            try {
                byte[] data = httpGetBytes(url, 180000);
                if (sha != null && !sha.isEmpty()) {
                    String got = sha256(data);
                    if (!got.equalsIgnoreCase(sha)) {
                        throw new Exception("安装包校验失败（sha256 不一致）");
                    }
                }
                try (FileOutputStream fos = new FileOutputStream(out)) {
                    fos.write(data);
                }
            } catch (Exception e) {
                err = e.getMessage();
            }
            final String ferr = err;
            act.runOnUiThread(() -> {
                pd.dismiss();
                if (ferr != null) {
                    new AlertDialog.Builder(act).setTitle("更新失败").setMessage(ferr)
                            .setPositiveButton("知道了", null).show();
                    return;
                }
                install(act, out);
            });
        }, "tangbot-update-download").start();
    }

    private static void install(Activity act, File apk) {
        if (Build.VERSION.SDK_INT >= 26 && !act.getPackageManager().canRequestPackageInstalls()) {
            new AlertDialog.Builder(act)
                    .setTitle("需要安装权限")
                    .setMessage("请允许 TangBot 安装应用，然后重新点下载并安装。")
                    .setPositiveButton("去设置", (d, w) -> {
                        Intent i = new Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                                Uri.parse("package:" + act.getPackageName()));
                        act.startActivity(i);
                    })
                    .setNegativeButton("取消", null)
                    .show();
            return;
        }
        Uri uri = Uri.parse("content://" + AUTHORITY + "/" + apk.getName());
        Intent i = new Intent(Intent.ACTION_VIEW);
        i.setDataAndType(uri, "application/vnd.android.package-archive");
        i.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION | Intent.FLAG_ACTIVITY_NEW_TASK);
        act.startActivity(i);
    }

    private static void toast(Activity act, String msg) {
        act.runOnUiThread(() -> Toast.makeText(act, msg, Toast.LENGTH_SHORT).show());
    }

    private static String httpGet(String url, int timeout) throws Exception {
        return new String(httpGetBytes(url, timeout), "UTF-8");
    }

    private static byte[] httpGetBytes(String url, int timeout) throws Exception {
        // 先探测是否支持 Range，支持就 8 路并发下载（单连接被限速时明显更快）
        long size = -1;
        boolean ranges = false;
        try {
            HttpURLConnection head = (HttpURLConnection) new URL(url).openConnection();
            head.setConnectTimeout(timeout);
            head.setReadTimeout(timeout);
            head.setRequestMethod("HEAD");
            head.setInstanceFollowRedirects(true);
            size = head.getContentLengthLong();
            String ar = head.getHeaderField("Accept-Ranges");
            ranges = ar != null && ar.toLowerCase().contains("bytes");
            head.disconnect();
        } catch (Exception ignored) {
        }
        if (size > 4L * 1024 * 1024 && ranges) {
            try {
                return rangedGet(url, timeout, size, 8);
            } catch (Exception ignored) {
                // 并发失败退回单连接
            }
        }
        HttpURLConnection c = (HttpURLConnection) new URL(url).openConnection();
        c.setConnectTimeout(timeout);
        c.setReadTimeout(timeout);
        c.setInstanceFollowRedirects(true);
        try (InputStream in = c.getInputStream(); ByteArrayOutputStream bos = new ByteArrayOutputStream()) {
            byte[] buf = new byte[8192];
            int n;
            while ((n = in.read(buf)) > 0) {
                bos.write(buf, 0, n);
            }
            return bos.toByteArray();
        } finally {
            c.disconnect();
        }
    }

    private static byte[] rangedGet(String url, int timeout, long size, int workers) throws Exception {
        final byte[] out = new byte[(int) size];
        final long chunk = (size + workers - 1) / workers;
        ExecutorService pool = Executors.newFixedThreadPool(workers);
        List<Future<?>> futures = new ArrayList<>();
        for (int i = 0; i < workers; i++) {
            final int idx = i;
            futures.add(pool.submit(() -> {
                long start = idx * chunk;
                long end = Math.min(start + chunk - 1, size - 1);
                if (start > end) return null;
                Exception last = null;
                for (int attempt = 0; attempt < 3; attempt++) {
                    HttpURLConnection c = (HttpURLConnection) new URL(url).openConnection();
                    c.setConnectTimeout(timeout);
                    c.setReadTimeout(timeout);
                    c.setInstanceFollowRedirects(true);
                    c.setRequestProperty("Range", "bytes=" + start + "-" + end);
                    try {
                        if (c.getResponseCode() != 206) throw new Exception("range HTTP " + c.getResponseCode());
                        try (InputStream in = c.getInputStream(); ByteArrayOutputStream bos = new ByteArrayOutputStream()) {
                            byte[] buf = new byte[8192];
                            int n;
                            while ((n = in.read(buf)) > 0) bos.write(buf, 0, n);
                            byte[] part = bos.toByteArray();
                            if (part.length != (int) (end - start + 1)) throw new Exception("short range part");
                            System.arraycopy(part, 0, out, (int) start, part.length);
                            return null;
                        }
                    } catch (Exception e) {
                        last = e;
                    } finally {
                        c.disconnect();
                    }
                }
                throw new Exception("range download failed: " + (last == null ? "" : last.getMessage()));
            }));
        }
        try {
            for (Future<?> f : futures) f.get();
        } finally {
            pool.shutdownNow();
        }
        return out;
    }

    private static String sha256(byte[] data) throws Exception {
        MessageDigest md = MessageDigest.getInstance("SHA-256");
        byte[] d = md.digest(data);
        StringBuilder sb = new StringBuilder();
        for (byte b : d) {
            sb.append(String.format("%02x", b));
        }
        return sb.toString();
    }
}
