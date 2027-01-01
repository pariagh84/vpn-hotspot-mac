package io.github.pariagh84.vpn;

import android.content.Context;
import android.net.ConnectivityManager;
import android.net.LinkProperties;
import android.net.Network;
import android.net.NetworkCapabilities;
import android.os.Handler;
import android.os.Looper;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;
import java.io.*;
import java.net.*;
import java.nio.charset.StandardCharsets;
import java.util.*;

/** Runs vpn-engine, which does the networking in a process of its own, and passes lines to and from it. */
final class Engine {
    interface Listener { void line(String json); }

    static final Map<String, Object[]> APPS = new HashMap<>();
    static { // name, first port, what it needs
        APPS.put("shir", new Object[]{"Shir o Khorshid", 20810, "psiphon"});
        APPS.put("azadi", new Object[]{"AzadiTunnel", 20820, "psiphon"});
        APPS.put("payload", new Object[]{"Payload Tunnel", 20840, ""});
        APPS.put("hotspot", new Object[]{"VPN Hotspot", 20850, "share"});
        APPS.put("kabootar", new Object[]{"Kabootar", 20860, "psiphon seed"});
    }

    private static Engine one;
    static synchronized Engine get(Context c) { if (one == null) one = new Engine(c.getApplicationContext()); return one; }

    final String name;
    volatile String state = "off", country = "", detail = "";
    volatile boolean sharing;
    private long since;
    private final Context app;
    private final Handler main = new Handler(Looper.getMainLooper());
    private final Set<Listener> listeners = new LinkedHashSet<>();
    private final Map<String, String> last = new LinkedHashMap<>(); // the newest of each event, for a window that opens later
    private Process process;
    private OutputStream input;
    private String network = "";

    private Engine(Context c) { app = c; name = (String) APPS.get(BuildConfig.KEY)[0]; }

    void listen(Listener l) { listeners.add(l); for (String s : new ArrayList<>(last.values())) l.line(s); }
    void forget(Listener l) { listeners.remove(l); }

    private String unpack(String asset) throws IOException {
        File f = new File(app.getNoBackupFilesDir(), BuildConfig.VERSION_CODE + "-" + asset);
        if (!f.exists()) {
            File tmp = new File(f.getPath() + ".new");
            try (InputStream in = app.getAssets().open(asset); OutputStream out = new FileOutputStream(tmp)) { byte[] b = new byte[1 << 16]; for (int n; (n = in.read(b)) > 0; ) out.write(b, 0, n); }
            if (!tmp.renameTo(f)) throw new IOException("rename");
        }
        return f.getPath();
    }

    synchronized void start() {
        if (process != null) return;
        try {
            Object[] a = APPS.get(BuildConfig.KEY);
            String lib = app.getApplicationInfo().nativeLibraryDir + "/", needs = (String) a[2];
            List<String> cmd = new ArrayList<>(Arrays.asList(lib + "libvpn-engine.so", "-name", name, "-dir", app.getNoBackupFilesDir() + "/engine", "-port", a[1].toString(), "-keep-system-proxy"));
            if (needs.contains("psiphon")) cmd.addAll(Arrays.asList("-psiphon", lib + "libpsiphon-core.so", "-psiphon-config", unpack("psiphon-config.json"), "-psiphon-servers", unpack("servers.txt")));
            if (needs.contains("seed")) cmd.addAll(Arrays.asList("-seed", unpack("proxies.txt")));
            if (needs.contains("share")) cmd.add("-share-other");
            ProcessBuilder b = new ProcessBuilder(cmd);
            b.environment().put("TMPDIR", app.getCacheDir().getPath());
            b.environment().put("HOME", app.getNoBackupFilesDir().getPath());
            b.redirectError(new File("/dev/null"));
            Process p = b.start();
            process = p;
            input = p.getOutputStream();
            network = "";
            new Thread(() -> read(p), "engine").start();
            tellNetwork();
        } catch (IOException e) { main.post(() -> line("{\"event\":\"state\",\"state\":\"failed\",\"detail\":\"The app is damaged. Install it again.\"}")); }
    }

    private void read(Process p) {
        try (BufferedReader r = new BufferedReader(new InputStreamReader(p.getInputStream(), StandardCharsets.UTF_8))) {
            for (String s; (s = r.readLine()) != null; ) { String l = s; main.post(() -> line(l)); }
        } catch (IOException ignored) { }
        synchronized (this) { if (process == p) { process = null; input = null; } }
        main.post(() -> { if (state.startsWith("connect")) line("{\"event\":\"state\",\"state\":\"failed\",\"detail\":\"The connection stopped unexpectedly. Try again.\"}"); });
    }

    /** One line from the engine, on the main thread. */
    private void line(String s) {
        try {
            JSONObject o = new JSONObject(s);
            String e = o.getString("event");
            switch (e) {
                case "tunnel": TunnelService.open(app, o.getString("detail")); return;
                case "state":
                    String before = state;
                    state = o.getString("state");
                    if (state.equals("connected")) { if (!before.equals("connected")) since = System.currentTimeMillis(); s = o.put("since", since).toString(); } // a window that opens later shows the right time
                    detail = o.optString("detail"); if (!state.equals("connected")) country = ""; break;
                case "country": country = o.optString("country"); break;
                case "share": sharing = o.getJSONObject("share").optBoolean("on"); break;
            }
            if (Arrays.asList("state", "country", "share", "regions", "formats", "using", "traffic").contains(e)) { last.remove(e); last.put(e, s); }
            if (Arrays.asList("state", "country", "share").contains(e)) TunnelService.refresh(app, this);
        } catch (JSONException ignored) { return; }
        for (Listener l : new ArrayList<>(listeners)) l.line(s);
    }

    void fail(String why) { line("{\"event\":\"state\",\"state\":\"failed\",\"detail\":" + JSONObject.quote(why) + "}"); }
    boolean busy() { return sharing || state.equals("connected") || state.equals("connecting"); }

    void send(String json) {
        start();
        write(json);
    }
    private synchronized void write(String json) {
        if (input == null) return;
        try { input.write((json + "\n").getBytes(StandardCharsets.UTF_8)); input.flush(); } catch (IOException ignored) { }
    }

    /** Tells the engine the phone's addresses when they change; Android does not let it look by itself. */
    void tellNetwork() {
        if (process == null) return;
        try {
            ConnectivityManager cm = app.getSystemService(ConnectivityManager.class);
            Network active = cm.getActiveNetwork();
            NetworkCapabilities caps = active == null ? null : cm.getNetworkCapabilities(active);
            LinkProperties link = active == null ? null : cm.getLinkProperties(active);
            String way = link == null ? "" : String.valueOf(link.getInterfaceName());
            List<JSONObject> found = new ArrayList<>();
            for (NetworkInterface i : Collections.list(NetworkInterface.getNetworkInterfaces())) {
                if (!i.isUp() || i.isLoopback() || i.isPointToPoint() || !i.getName().matches("(wlan|ap|swlan|softap|eth|rndis|usb|ncm|bt-pan|bnep).*")) continue;
                for (InetAddress a : Collections.list(i.getInetAddresses())) {
                    if (!(a instanceof Inet4Address) || !a.isSiteLocalAddress()) continue;
                    String ip = a.getHostAddress();
                    boolean iphone = ip.matches("172\\.20\\.10\\.\\d+"), hosting = !i.getName().equals(way) && (!i.getName().startsWith("wlan0") || ip.endsWith(".1"));
                    JSONObject o = new JSONObject().put("ip", ip).put("iface", i.getName()).put("iphone", iphone && !hosting).put("hosting", hosting);
                    if (hosting) found.add(0, o); else found.add(o);
                }
            }
            String s = new JSONObject().put("cmd", "network").put("addrs", new JSONArray(found)).put("vpn", caps != null && caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN)).toString();
            if (!s.equals(network)) { network = s; write(s); }
        } catch (SocketException | JSONException | RuntimeException ignored) { }
    }
}
