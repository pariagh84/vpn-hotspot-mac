package io.github.pariagh84.vpn;

import android.content.Context;
import org.json.JSONException;
import org.json.JSONObject;
import java.io.*;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;

/** What the page saves. Only the window's process uses it. */
final class Store {
    private final File folder;
    Store(Context c) { folder = c.getNoBackupFilesDir(); }
    private File store() { return new File(folder, "page.json"); }
    private JSONObject saved;
    synchronized JSONObject saved() {
        if (saved == null) try { saved = new JSONObject(new String(Files.readAllBytes(store().toPath()), StandardCharsets.UTF_8)); } catch (IOException | JSONException e) { saved = new JSONObject(); }
        return saved;
    }
    synchronized void save(String key, String value) {
        try {
            saved().put(key, value);
            File tmp = new File(store().getPath() + ".new");
            Files.write(tmp.toPath(), saved().toString().getBytes(StandardCharsets.UTF_8));
            tmp.renameTo(store());
        } catch (IOException | JSONException ignored) { }
    }
}
