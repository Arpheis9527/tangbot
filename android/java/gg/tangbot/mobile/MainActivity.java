package gg.tangbot.mobile;

import android.app.Activity;
import android.os.Bundle;
import android.view.WindowManager;
import android.webkit.WebChromeClient;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.webkit.JavascriptInterface;

import java.io.File;
import java.io.IOException;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;

public class MainActivity extends Activity {
    private WebView web;
    private volatile boolean starting;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);

        web = new WebView(this);
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true);
        s.setDatabaseEnabled(true);
        s.setAllowFileAccess(false);
        s.setAllowContentAccess(false);
        s.setSupportZoom(false);
        s.setMixedContentMode(WebSettings.MIXED_CONTENT_ALWAYS_ALLOW);
        s.setCacheMode(WebSettings.LOAD_DEFAULT);
        web.setWebViewClient(new WebViewClient());
        // 没有 WebChromeClient 时 WebView 会吞掉 alert/confirm，页面按钮看起来"没反应"
        web.setWebChromeClient(new WebChromeClient());
        web.addJavascriptInterface(new UpdateBridge(), "TangBotNative");
        web.setBackgroundColor(0xFF05070A);
        setContentView(web);

        showLoading("正在启动本地引擎…");
        startEngine();
        // 启动后检查更新（失败静默，不影响使用）

    }

    @Override
    protected void onResume() {
        super.onResume();
        new android.os.Handler(android.os.Looper.getMainLooper()).postDelayed(() -> Updater.check(this), 1200);
    }

    private class UpdateBridge {
        @JavascriptInterface
        public void checkUpdate() {
            runOnUiThread(() -> Updater.check(MainActivity.this, true));
        }
    }

    private void showLoading(String text) {
        String html = "<html><head><meta name='viewport' content='width=device-width,initial-scale=1'>"
                + "<style>body{margin:0;height:100vh;display:flex;align-items:center;justify-content:center;"
                + "background:#05070a;color:#c8ff45;font:14px/1.8 ui-monospace,monospace;padding:24px;"
                + "text-align:center}</style></head><body><div>" + text + "</div></body></html>";
        web.loadDataWithBaseURL(null, html, "text/html", "utf-8", null);
    }

    private String readText(File f) {
        try {
            byte[] b = Files.readAllBytes(f.toPath());
            return new String(b, StandardCharsets.UTF_8).trim();
        } catch (IOException e) {
            return "";
        }
    }

    /** 已有引擎还活着就直接复用，避免 Activity 重建时起第二个引擎。 */
    private boolean loadIfAlive(String line) {
        if (line == null) return false;
        String[] parts = line.trim().split("\\s+");
        if (parts.length < 2) return false;
        final String url = "http://127.0.0.1:" + parts[0] + "/?t=" + parts[1];
        HttpURLConnection c = null;
        try {
            c = (HttpURLConnection) new URL(url).openConnection();
            c.setConnectTimeout(800);
            c.setReadTimeout(1500);
            c.setRequestMethod("GET");
            int code = c.getResponseCode();
            if (code == 200) {
                runOnUiThread(() -> web.loadUrl(url));
                return true;
            }
        } catch (Exception ignored) {
            return false;
        } finally {
            if (c != null) c.disconnect();
        }
        return false;
    }

    private void startEngine() {
        if (starting) return;
        starting = true;
        final File dir = getFilesDir();
        final File okFile = new File(dir, "engine.txt");
        final File errFile = new File(dir, "engine.err");

        new Thread(() -> {
            if (okFile.exists() && loadIfAlive(readText(okFile))) {
                return;
            }
            //noinspection ResultOfMethodCallIgnored
            okFile.delete();
            //noinspection ResultOfMethodCallIgnored
            errFile.delete();

            try {
                Native.start(dir.getAbsolutePath());
            } catch (Throwable t) {
                runOnUiThread(() -> showLoading("加载本地引擎失败<br>" + t));
                return;
            }
            long deadline = System.currentTimeMillis() + 30000;
            while (System.currentTimeMillis() < deadline) {
                if (errFile.exists()) {
                    String err = readText(errFile);
                    runOnUiThread(() -> showLoading("启动失败<br>" + err));
                    return;
                }
                if (okFile.exists() && loadIfAlive(readText(okFile))) {
                    return;
                }
                try {
                    Thread.sleep(200);
                } catch (InterruptedException ignored) {
                }
            }
            runOnUiThread(() -> showLoading("启动超时<br>请杀掉 App 重新打开"));
        }).start();
    }

    @Override
    public void onBackPressed() {
        if (web != null && web.canGoBack()) {
            web.goBack();
        } else {
            super.onBackPressed();
        }
    }
}
