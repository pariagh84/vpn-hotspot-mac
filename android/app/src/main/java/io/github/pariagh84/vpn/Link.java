package io.github.pariagh84.vpn;

import android.app.Service;
import android.content.*;
import android.os.*;
import org.json.JSONException;
import org.json.JSONObject;
import java.io.*;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.LinkedBlockingQueue;
import java.util.function.Consumer;

/**
 * Lines between the window and the engine. The window is a process of its own,
 * because Android may end a process that shows web content at any time, for
 * example when Google Play services updates itself. The VPN has to go on then.
 */
final class Link {
    private static final String CONTROL = "shell"; // the window's own wishes: listen, network, fail
    private final Context context;
    private final Consumer<String> line;
    private final Runnable lost;
    private final Handler main = new Handler(Looper.getMainLooper());
    private final LinkedBlockingQueue<String> out = new LinkedBlockingQueue<>();
    private boolean listening;
    private Pipe pipe;

    Link(Context c, Consumer<String> line, Runnable lost) {
        context = c; this.line = line; this.lost = lost;
        c.bindService(new Intent(c, Host.class), connection, Context.BIND_AUTO_CREATE | Context.BIND_IMPORTANT);
    }

    private final ServiceConnection connection = new ServiceConnection() {
        @Override public void onServiceConnected(ComponentName n, IBinder b) {
            Message m = Message.obtain();
            m.replyTo = new Messenger(new Handler(Looper.getMainLooper(), got -> {
                ParcelFileDescriptor fd = Build.VERSION.SDK_INT >= 33 ? got.getData().getParcelable("fd", ParcelFileDescriptor.class) : got.getData().getParcelable("fd");
                if (fd == null) return true;
                if (listening && !String.valueOf(out.peek()).contains("listen")) { LinkedBlockingQueue<String> rest = new LinkedBlockingQueue<>(out); out.clear(); control("listen", ""); out.addAll(rest); }
                pipe = new Pipe(fd, out, s -> main.post(() -> line.accept(s)), () -> { });
                return true;
            }));
            try { new Messenger(b).send(m); } catch (RemoteException ignored) { }
        }
        @Override public void onServiceDisconnected(ComponentName n) { if (pipe != null) pipe.close(); pipe = null; lost.run(); } // Android starts it again
    };

    void send(String json) { out.add(json); }
    private void control(String what, String why) { try { out.add(new JSONObject().put(CONTROL, what).put("why", why).toString()); } catch (JSONException ignored) { } }
    void listen() { listening = true; control("listen", ""); }
    void network() { control("network", ""); }
    void fail(String why) { control("fail", why); }
    void close() { context.unbindService(connection); if (pipe != null) pipe.close(); }

    /** One end of the line. What is in the queue goes out, what comes in goes to the reader. */
    static final class Pipe {
        private final ParcelFileDescriptor fd;
        private final Thread writer;
        private volatile boolean closed;
        Pipe(ParcelFileDescriptor fd, LinkedBlockingQueue<String> out, Consumer<String> in, Runnable end) {
            this.fd = fd;
            writer = new Thread(() -> {
                try (OutputStream o = new BufferedOutputStream(new FileOutputStream(fd.getFileDescriptor()), 1 << 16)) {
                    while (!closed) { o.write((out.take() + "\n").getBytes(StandardCharsets.UTF_8)); if (out.isEmpty()) o.flush(); }
                } catch (IOException | InterruptedException ignored) { }
            }, "to the other side");
            writer.start();
            new Thread(() -> {
                try (BufferedReader r = new BufferedReader(new InputStreamReader(new FileInputStream(fd.getFileDescriptor()), StandardCharsets.UTF_8))) {
                    for (String s; !closed && (s = r.readLine()) != null; ) in.accept(s);
                } catch (IOException ignored) { }
                close(); end.run();
            }, "from the other side").start();
        }
        synchronized void close() {
            if (closed) return;
            closed = true; writer.interrupt();
            try { android.system.Os.shutdown(fd.getFileDescriptor(), android.system.OsConstants.SHUT_RDWR); } catch (android.system.ErrnoException ignored) { }
            try { fd.close(); } catch (IOException ignored) { }
        }
    }

    /** The engine's side, in the same process as the tunnel. */
    public static final class Host extends Service {
        private final Handler main = new Handler(Looper.getMainLooper());
        @Override public IBinder onBind(Intent i) {
            return new Messenger(new Handler(Looper.getMainLooper(), m -> {
                try {
                    ParcelFileDescriptor[] two = ParcelFileDescriptor.createSocketPair();
                    Bundle b = new Bundle(); b.putParcelable("fd", two[1]);
                    Message a = Message.obtain(); a.setData(b);
                    m.replyTo.send(a); two[1].close();
                    serve(two[0]);
                } catch (IOException | RemoteException ignored) { }
                return true;
            })).getBinder();
        }
        private void serve(ParcelFileDescriptor fd) {
            Engine e = Engine.get(this);
            LinkedBlockingQueue<String> out = new LinkedBlockingQueue<>();
            Engine.Listener l = out::add;
            new Pipe(fd, out, s -> main.post(() -> wish(e, l, s)), () -> main.post(() -> e.forget(l)));
        }
        private static void wish(Engine e, Engine.Listener l, String s) {
            try {
                JSONObject o = new JSONObject(s);
                switch (o.optString(CONTROL)) {
                    case "": e.send(s); break;
                    case "listen": e.start(); e.forget(l); e.listen(l); break;
                    case "network": e.tellNetwork(); break;
                    case "fail": e.fail(o.optString("why")); break;
                }
            } catch (JSONException ignored) { }
        }
    }
}
