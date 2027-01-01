package io.github.pariagh84.vpn;

import android.app.*;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.content.pm.ServiceInfo;
import android.graphics.drawable.Icon;
import android.net.ConnectivityManager;
import android.net.LocalSocket;
import android.net.LocalSocketAddress;
import android.net.Network;
import android.net.VpnService;
import android.os.*;
import java.io.FileDescriptor;
import java.io.IOException;
import java.util.Locale;

/** Opens the tunnel for every app, and keeps the connection or the sharing going while the window is away. */
public final class TunnelService extends VpnService {
    private static TunnelService running;
    private static String waiting; // a socket that wants the tunnel before the service is up
    private final Handler main = new Handler(Looper.getMainLooper());
    private ConnectivityManager.NetworkCallback watch;
    private PowerManager.WakeLock awake;

    static void begin(Context c) { c.startForegroundService(new Intent(c, TunnelService.class)); }

    static void open(Context c, String path) {
        if (running != null) running.open(path);
        else { waiting = path; try { begin(c); } catch (RuntimeException e) { answer(path, null); } }
    }

    /** Follows the engine: a changed notice, or the end of the service. */
    static void refresh(Context c, Engine e) {
        if (running == null) { if (e.sharing) try { begin(c); } catch (RuntimeException ignored) { } return; } // Android may refuse from the background
        if (e.busy()) running.getSystemService(NotificationManager.class).notify(1, running.notice());
        else { running.stopForeground(STOP_FOREGROUND_REMOVE); running.stopSelf(); }
    }

    @Override public void onCreate() {
        super.onCreate();
        NotificationChannel ch = new NotificationChannel("status", "Connection", NotificationManager.IMPORTANCE_LOW);
        ch.setShowBadge(false);
        getSystemService(NotificationManager.class).createNotificationChannel(ch);
        awake = getSystemService(PowerManager.class).newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "vpn:share");
        watch = new ConnectivityManager.NetworkCallback() {
            @Override public void onAvailable(Network n) { main.post(() -> engine().tellNetwork()); }
            @Override public void onLost(Network n) { main.post(() -> engine().tellNetwork()); }
        };
        getSystemService(ConnectivityManager.class).registerDefaultNetworkCallback(watch);
        main.post(look);
    }
    /** Starting a hotspot tells nobody, so this looks now and then. */
    private final Runnable look = new Runnable() {
        @Override public void run() {
            engine().tellNetwork();
            // Other devices lose the connection when this phone sleeps.
            if (engine().sharing && !awake.isHeld()) awake.acquire(); else if (!engine().sharing && awake.isHeld()) awake.release();
            main.postDelayed(this, 4000);
        }
    };
    private Engine engine() { return Engine.get(this); }

    @Override public int onStartCommand(Intent i, int flags, int id) {
        if (i != null && "stop".equals(i.getAction())) {
            engine().send("{\"cmd\":\"disconnect\"}");
            if (engine().sharing) engine().send("{\"cmd\":\"share\",\"on\":false}");
            return START_NOT_STICKY;
        }
        if (Build.VERSION.SDK_INT >= 34) startForeground(1, notice(), ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE); else startForeground(1, notice());
        running = this;
        if (waiting != null) { String w = waiting; waiting = null; open(w); }
        return START_NOT_STICKY;
    }

    private Notification notice() {
        Engine e = engine();
        String text = e.state.equals("connected") ? "Connected" + (e.country.isEmpty() ? "" : " through " + new Locale("", e.country).getDisplayCountry(Locale.ENGLISH)) : e.state.equals("connecting") ? "Connecting" : e.sharing ? "Sharing with other devices" : "Starting";
        PendingIntent show = PendingIntent.getActivity(this, 0, new Intent(this, MainActivity.class), PendingIntent.FLAG_IMMUTABLE);
        PendingIntent stop = PendingIntent.getService(this, 1, new Intent(this, TunnelService.class).setAction("stop"), PendingIntent.FLAG_IMMUTABLE);
        Notification.Builder b = new Notification.Builder(this, "status").setSmallIcon(R.drawable.status).setContentTitle(e.name).setContentText(text).setContentIntent(show).setOngoing(true).setOnlyAlertOnce(true)
            .addAction(new Notification.Action.Builder(Icon.createWithResource(this, R.drawable.status), "Disconnect", stop).build());
        if (Build.VERSION.SDK_INT >= 31) b.setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE);
        return b.build();
    }

    private void open(String path) {
        ParcelFileDescriptor tun = null;
        try {
            Builder b = new Builder().setSession(engine().name).setMtu(1500).addAddress("10.254.210.2", 30).addAddress("fd6e:a81b:704f::2", 126).addDnsServer("1.1.1.1").addDnsServer("8.8.8.8")
                .addRoute("2000::", 3).setBlocking(false).addDisallowedApplication(getPackageName()) // or its own connection would go in circles
                .setConfigureIntent(PendingIntent.getActivity(this, 0, new Intent(this, MainActivity.class), PendingIntent.FLAG_IMMUTABLE));
            routes(b, 0, 0);
            if (Build.VERSION.SDK_INT >= 29) b.setMetered(false);
            tun = b.establish(); // null without the user's permission
        } catch (PackageManager.NameNotFoundException | RuntimeException ignored) { }
        answer(path, tun);
    }

    private static final long[][] HOME = {{0x0A000000L, 8}, {0xAC100000L, 12}, {0xC0A80000L, 16}, {0xA9FE0000L, 16}, {0xE0000000L, 3}, {0, 8}, {0x7F000000L, 8}};
    /** Everything but the local network, so that printers and other devices stay reachable. */
    private static void routes(Builder b, long net, int bits) {
        boolean split = false;
        for (long[] h : HOME) {
            if (bits >= h[1] && (net >> (32 - h[1])) == (h[0] >> (32 - h[1]))) return;
            if (bits < h[1] && (bits == 0 || (h[0] >> (32 - bits)) == (net >> (32 - bits)))) split = true;
        }
        if (split) { routes(b, net, bits + 1); routes(b, net | 1L << (31 - bits), bits + 1); }
        else b.addRoute((net >> 24 & 255) + "." + (net >> 16 & 255) + "." + (net >> 8 & 255) + "." + (net & 255), bits);
    }

    /** Hands the tunnel to the engine, which waits at path. Without one it says no. */
    private static void answer(String path, ParcelFileDescriptor tun) {
        new Thread(() -> {
            try (LocalSocket s = new LocalSocket()) {
                s.connect(new LocalSocketAddress(path, LocalSocketAddress.Namespace.FILESYSTEM));
                if (tun != null) s.setFileDescriptorsForSend(new FileDescriptor[]{tun.getFileDescriptor()});
                s.getOutputStream().write(tun != null ? 1 : 0);
                s.getOutputStream().flush();
            } catch (IOException ignored) { }
            try { if (tun != null) tun.close(); } catch (IOException ignored) { } // the engine has its own copy
        }).start();
    }

    /** Another VPN took over, or the user ended it in the settings. */
    @Override public void onRevoke() { engine().send("{\"cmd\":\"disconnect\"}"); }

    @Override public void onDestroy() {
        if (running == this) running = null;
        main.removeCallbacksAndMessages(null);
        getSystemService(ConnectivityManager.class).unregisterNetworkCallback(watch);
        if (awake.isHeld()) awake.release();
        super.onDestroy();
    }
}
