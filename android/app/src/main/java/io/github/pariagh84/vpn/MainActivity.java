package io.github.pariagh84.vpn;

import android.app.Activity;
import android.content.*;
import android.content.pm.PackageManager;
import android.content.res.Configuration;
import android.database.Cursor;
import android.net.Uri;
import android.net.VpnService;
import android.os.*;
import android.provider.OpenableColumns;
import android.view.*;
import android.webkit.*;
import android.widget.FrameLayout;
import org.json.*;
import java.io.*;
import java.nio.charset.StandardCharsets;
import java.util.*;

/** The window: the page that all systems share, and what the page asks of the phone. */
public final class MainActivity extends Activity {
    private WebView web;
    private Link engine;        // in the other process
    private Store store;
    private final String name = (String) Engine.APPS.get(BuildConfig.KEY)[0];
    private boolean ready;
    private String connect;      // waits for the permission
    private JSONObject file;     // waits for the place to save
    private int asking;          // the id of the question that a file window answers
    private final List<String> later = new ArrayList<>(); // for the page, before it is there

    @Override protected void onCreate(Bundle b) {
        super.onCreate(b);
        store = new Store(this);
        engine = new Link(this, this::line, () -> line("{\"event\":\"state\",\"state\":\"off\"}"));
        if (Build.VERSION.SDK_INT >= 30) getWindow().setDecorFitsSystemWindows(false);
        else getWindow().getDecorView().setSystemUiVisibility(View.SYSTEM_UI_FLAG_LAYOUT_STABLE | View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN | View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION);
        web = new WebView(this);
        FrameLayout root = new FrameLayout(this);
        root.addView(web, -1, -1);
        setContentView(root);
        web.setBackgroundColor(getColor(R.color.bg));
        web.setOverScrollMode(View.OVER_SCROLL_NEVER);
        web.setVerticalScrollBarEnabled(false);
        web.setLongClickable(true);
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setAllowFileAccess(false);
        s.setAllowContentAccess(false);
        s.setTextZoom(100);
        web.addJavascriptInterface(new Object() { @JavascriptInterface public void postMessage(String m) { runOnUiThread(() -> message(m)); } }, "Shell");
        // The page is part of the app; nothing may load in its place.
        web.setWebViewClient(new WebViewClient() {
            @Override public boolean shouldOverrideUrlLoading(WebView v, WebResourceRequest r) { return true; }
            @Override public WebResourceResponse shouldInterceptRequest(WebView v, WebResourceRequest r) { return "data".equals(r.getUrl().getScheme()) ? null : new WebResourceResponse("text/plain", "utf-8", new ByteArrayInputStream(new byte[0])); }
            @Override public boolean onRenderProcessGone(WebView v, RenderProcessGoneDetail d) { recreate(); return true; }
        });
        root.setOnApplyWindowInsetsListener((v, in) -> {
            float d = getResources().getDisplayMetrics().density;
            int top, low;
            if (Build.VERSION.SDK_INT >= 30) { top = in.getInsets(WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout()).top; low = in.getInsets(WindowInsets.Type.systemBars()).bottom; int keys = in.getInsets(WindowInsets.Type.ime()).bottom; root.setPadding(0, 0, 0, keys); if (keys > 0) low = 0; }
            else { top = in.getSystemWindowInsetTop(); low = in.getSystemWindowInsetBottom(); }
            inset = "document.documentElement.style.setProperty('--top','" + top / d + "px');document.documentElement.style.setProperty('--low','" + low / d + "px')";
            run(inset);
            return in;
        });
        if (Build.VERSION.SDK_INT >= 33) getOnBackInvokedDispatcher().registerOnBackInvokedCallback(0, this::onBackPressed);
        load();
        opened(getIntent());
    }
    private String inset = "";

    private boolean night() { return (getResources().getConfiguration().uiMode & Configuration.UI_MODE_NIGHT_MASK) == Configuration.UI_MODE_NIGHT_YES; }

    private void load() {
        boolean light = !night() && !Arrays.asList("shir", "payload").contains(BuildConfig.KEY);
        if (Build.VERSION.SDK_INT >= 30) { int m = WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS | WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS; getWindow().getInsetsController().setSystemBarsAppearance(light ? m : 0, m); }
        try (InputStream in = getAssets().open("page.html")) {
            ByteArrayOutputStream o = new ByteArrayOutputStream(); byte[] b = new byte[1 << 16]; for (int n; (n = in.read(b)) > 0; ) o.write(b, 0, n);
            String start = "<script>window.PLATFORM='android';window.STORE=" + store.saved().toString().replace("<", "\\u003c") + "</script>";
            web.loadDataWithBaseURL(null, o.toString("UTF-8").replace("<!--shell-->", start), "text/html", "utf-8", null);
        } catch (IOException e) { finish(); }
    }

    private void line(String json) { run("fromEngine(" + json + ")"); }
    private void run(String js) { if (ready) web.evaluateJavascript(js, null); else later.add(js); }
    private void answer(int id, Object value) { try { run("fromShell(" + new JSONObject().put("id", id).put("value", value) + ")"); } catch (JSONException ignored) { } }
    private void toast(String t) { run("toast(" + JSONObject.quote(t) + ")"); }

    private void message(String text) {
        try {
            JSONObject m = new JSONObject(text);
            ClipboardManager clip = getSystemService(ClipboardManager.class);
            switch (m.optString("app")) {
                case "": command(m, text); break;
                case "ready":
                    ready = true;
                    for (String js : later) web.evaluateJavascript(js, null);
                    later.clear();
                    web.evaluateJavascript(inset, null);
                    engine.listen();
                    break;
                case "copy": clip.setPrimaryClip(ClipData.newPlainText(name, m.optString("text"))); break;
                case "paste": {
                    ClipData c = clip.getPrimaryClip();
                    answer(m.optInt("id"), c == null || c.getItemCount() == 0 ? "" : String.valueOf(c.getItemAt(0).coerceToText(this)));
                    break;
                }
                case "store": store.save(m.getString("key"), m.getString("value")); break;
                case "open": {
                    Uri u = Uri.parse(m.optString("url"));
                    if (!Arrays.asList("tg", "https").contains(String.valueOf(u.getScheme()))) break;
                    Intent i = new Intent(Intent.ACTION_VIEW, u);
                    // This app opens these links too, so look for another one first.
                    for (android.content.pm.ResolveInfo r : getPackageManager().queryIntentActivities(i, 0)) if (!r.activityInfo.packageName.equals(getPackageName())) { i.setPackage(r.activityInfo.packageName); break; }
                    try { if (i.getPackage() == null) throw new ActivityNotFoundException(); startActivity(i); } catch (ActivityNotFoundException e) { toast("No app on this phone opens this link. Is Telegram installed?"); }
                    break;
                }
                case "openFile": asking = m.optInt("id"); startActivityForResult(new Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*").putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true), 2); break;
                case "save": file = m; startActivityForResult(new Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("application/octet-stream").putExtra(Intent.EXTRA_TITLE, m.optString("name")), 3); break;
                case "forget": { File f = new File(m.optString("path")); if (folder().equals(f.getParentFile())) f.delete(); break; }
            }
        } catch (JSONException | ActivityNotFoundException ignored) { }
    }

    private void command(JSONObject m, String text) {
        boolean on = m.optString("cmd").equals("connect"), share = m.optString("cmd").equals("share") && m.optBoolean("on");
        if (on || share) {
            if (Build.VERSION.SDK_INT >= 33 && checkSelfPermission(android.Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) requestPermissions(new String[]{android.Manifest.permission.POST_NOTIFICATIONS}, 0);
        }
        if (on) {
            Intent ask = VpnService.prepare(this);
            if (ask != null) { connect = text; startActivityForResult(ask, 1); return; }
            TunnelService.begin(this);
        }
        engine.send(text);
    }

    @Override protected void onActivityResult(int what, int result, Intent data) {
        if (what == 1) {
            String c = connect; connect = null;
            if (result == RESULT_OK && c != null) { TunnelService.begin(this); engine.send(c); }
            else engine.fail("Android did not get your permission for a VPN. It is needed to cover every app. If another VPN is set to always on, turn that off first.");
        } else if (what == 2) {
            JSONArray got = new JSONArray();
            if (result == RESULT_OK && data != null) {
                if (data.getClipData() != null) for (int i = 0; i < data.getClipData().getItemCount(); i++) got.put(keep(data.getClipData().getItemAt(i).getUri()));
                else if (data.getData() != null) got.put(keep(data.getData()));
            }
            JSONArray good = new JSONArray();
            for (int i = 0; i < got.length(); i++) if (!got.isNull(i)) good.put(got.opt(i));
            if (got.length() > good.length()) toast("Choose a file that ends in .ehi or .hat.");
            answer(asking, good);
        } else if (what == 3 && file != null) {
            String said = "";
            if (result == RESULT_OK && data != null && data.getData() != null) {
                try (OutputStream o = getContentResolver().openOutputStream(data.getData(), "wt")) { o.write(file.optString("text").getBytes(StandardCharsets.UTF_8)); said = "Saved"; } catch (IOException | RuntimeException e) { said = "The file could not be saved there"; }
            }
            answer(file.optInt("id"), said);
            file = null;
        }
    }

    private File folder() { return new File(getNoBackupFilesDir(), "files"); }

    /** A private copy of a file, so that it stays when the original goes. */
    private JSONObject keep(Uri u) {
        String name = u.getLastPathSegment();
        try (Cursor c = getContentResolver().query(u, new String[]{OpenableColumns.DISPLAY_NAME}, null, null, null)) { if (c != null && c.moveToFirst()) name = c.getString(0); } catch (RuntimeException ignored) { }
        String end = name == null ? "" : name.substring(name.lastIndexOf('.') + 1).toLowerCase(Locale.ROOT);
        if (!Arrays.asList("ehi", "hat", "ha").contains(end)) return null;
        folder().mkdirs();
        File to = new File(folder(), UUID.randomUUID() + "." + end);
        try (InputStream in = getContentResolver().openInputStream(u); OutputStream out = new FileOutputStream(to)) {
            byte[] b = new byte[1 << 16]; int all = 0; for (int n; (n = in.read(b)) > 0 && (all += n) < 4 << 20; ) out.write(b, 0, n);
            return new JSONObject().put("path", to.getPath()).put("name", name);
        } catch (IOException | JSONException | RuntimeException e) { return null; }
    }

    /** A file or a link that another app gave. */
    private void opened(Intent i) {
        if (i == null || (i.getFlags() & Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY) != 0) return;
        Uri u = Intent.ACTION_SEND.equals(i.getAction()) ? i.getParcelableExtra(Intent.EXTRA_STREAM) : i.getData();
        if (BuildConfig.KEY.equals("payload") && u != null) { JSONObject f = keep(u); if (f != null) run("openedFile(" + f + ")"); else toast("This is not a .ehi or .hat file."); }
        if (BuildConfig.KEY.equals("kabootar")) { String t = i.getStringExtra(Intent.EXTRA_TEXT); if (t == null && u != null) t = u.toString(); if (t != null) run("openedLink(" + JSONObject.quote(t) + ")"); }
    }
    @Override protected void onNewIntent(Intent i) { super.onNewIntent(i); opened(i); }

    @Override protected void onResume() { super.onResume(); engine.network(); }
    @Override public void onBackPressed() { web.evaluateJavascript("back()", v -> { if (!"true".equals(v)) moveTaskToBack(true); }); }
    @Override protected void onDestroy() { engine.close(); web.destroy(); super.onDestroy(); }
}
