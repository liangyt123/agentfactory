package io.agentfactory.mobile;

import static org.junit.Assert.*;
import android.content.ContentResolver;
import android.content.ContentUris;
import android.content.ContentValues;
import android.content.Context;
import android.content.Intent;
import android.database.Cursor;
import android.media.MediaExtractor;
import android.media.MediaFormat;
import android.media.MediaMetadataRetriever;
import android.net.Uri;
import android.os.Environment;
import android.provider.MediaStore;
import androidx.test.ext.junit.runners.AndroidJUnit4;
import androidx.test.platform.app.InstrumentationRegistry;
import androidx.test.uiautomator.By;
import androidx.test.uiautomator.BySelector;
import androidx.test.uiautomator.StaleObjectException;
import android.os.SystemClock;
import androidx.test.uiautomator.UiDevice;
import androidx.test.uiautomator.UiObject2;
import androidx.test.uiautomator.Until;
import java.io.File;
import java.io.FileOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.util.HashSet;
import java.util.Set;
import java.util.UUID;
import org.json.JSONObject;
import org.junit.Test;
import org.junit.runner.RunWith;

@RunWith(AndroidJUnit4.class)
public final class EmulatorFlowTest {
    private static final long TIMEOUT = 30000;
    private final Context app = InstrumentationRegistry.getInstrumentation().getTargetContext();
    private final ContentResolver resolver = app.getContentResolver();
    private final UiDevice device = UiDevice.getInstance(InstrumentationRegistry.getInstrumentation());

    @Test public void systemPickerPreviewExportAndReopen() throws Exception {
        String name = "AF-P0-" + UUID.randomUUID();
        Uri input = fixture(name + ".mp4");
        Uri exported = null;
        try {
            Set<Long> prior = outputs();
            Intent launch = app.getPackageManager().getLaunchIntentForPackage(app.getPackageName());
            assertNotNull("app has no launcher activity", launch);
            app.startActivity(launch.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK));
            click("import_video");
            // Exercise the real system document picker, not a fake ActivityResult.
            UiObject2 file = device.wait(Until.findObject(By.textContains(name)), 6000);
            if (file == null) {
                UiObject2 roots = device.findObject(By.desc("Show roots"));
                if (roots != null) roots.click();
                UiObject2 downloads = device.wait(Until.findObject(By.text("Downloads")), 3000);
                if (downloads != null) downloads.click();
                file = device.wait(Until.findObject(By.textContains(name)), TIMEOUT);
            }
            assertNotNull("fixture not visible in system Downloads picker", file);
            file.click();
            awaitStatus("导入视频已出画");
            click("export_video");
            awaitStatus("已导出到 Movies/AgentFactory");

            Set<Long> after = outputs();
            after.removeAll(prior);
            assertEquals("expected exactly one new public MP4", 1, after.size());
            exported = ContentUris.withAppendedId(MediaStore.Video.Media.EXTERNAL_CONTENT_URI, after.iterator().next());
            click("reopen_video");
            awaitStatus("导出视频已出画");

            JSONObject source = inspect(input);
            JSONObject result = inspect(exported);
            assertEquals("video/avc", result.getString("video"));
            assertEquals("audio/mp4a-latm", result.getString("audio"));
            assertEquals(source.getInt("track_count"), result.getInt("track_count"));
            assertEquals(2, result.getInt("track_count"));
            assertEquals(3000, source.getLong("duration_ms"), 120);
            assertEquals(source.getLong("duration_ms"), result.getLong("duration_ms"), 120);
            try (InputStream in = resolver.openInputStream(exported);
                 OutputStream out = new FileOutputStream(new File(app.getFilesDir(), "p0-export.mp4"))) {
                copy(in, out);
            }
            JSONObject receipt = new JSONObject().put("import", "system ACTION_OPEN_DOCUMENT")
                    .put("input_rendering_start", true).put("export_rendering_start", true)
                    .put("source", source).put("output", result);
            try (OutputStream out = new FileOutputStream(new File(app.getFilesDir(), "p0-receipt.json"))) {
                out.write(receipt.toString(2).getBytes(java.nio.charset.StandardCharsets.UTF_8));
            }
        } finally {
            resolver.delete(input, null, null);
            if (exported != null) resolver.delete(exported, null, null);
        }
    }

    @Test public void offlineNativeSubtitleInventory() throws Exception {
        assertTrue("must be the unprivileged app UID", android.os.Process.myUid() >= 10000);
        assertEquals(android.content.pm.PackageManager.PERMISSION_DENIED,
                app.checkSelfPermission(android.Manifest.permission.INTERNET));
        assertEquals(1, android.provider.Settings.Global.getInt(resolver,
                android.provider.Settings.Global.AIRPLANE_MODE_ON, 0));

        String srt = "1\n00:00:00,250 --> 00:00:01,400\n离线第一句\n\n"
                + "2\n00:00:01,800 --> 00:00:02,950\n再看第二句\n";
        String transcript = "{\"segments\":[{\"start\":0.25,\"end\":1.4,\"text\":\"离线第一句\"},"
                + "{\"start\":1.8,\"end\":2.95,\"text\":\"再看第二句\"}]}";
        String uuid = UUID.randomUUID().toString();
        String srtName = "AF-SRT-" + uuid + ".srt";
        String okName = "AF-JSON-GOOD-" + uuid + ".json";
        String badName = "AF-JSON-BAD-" + uuid + ".json";
        Uri srtUri = putDownload(srtName, "application/x-subrip", srt);
        Uri goodUri = putDownload(okName, "application/json", transcript);
        // Independently specified wrong number. Input bytes are the only changes.
        Uri badUri = putDownload(badName, "application/json", transcript.replace("2.95", "2.84"));
        try {
            File report = new File(app.getFilesDir(), "subtitle-inventory.json");
            assertFalse("test requires a fresh app installation", report.exists());
            Intent launch = app.getPackageManager().getLaunchIntentForPackage(app.getPackageName());
            assertNotNull(launch);
            app.startActivity(launch.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK));
            pickSubtitlePair(displayName(srtUri), displayName(goodUri));
            awaitStatus("字幕校验通过：2 条");
            byte[] raw = java.nio.file.Files.readAllBytes(report.toPath());
            JSONObject inventory = new JSONObject(new String(raw, java.nio.charset.StandardCharsets.UTF_8));
            JSONObject sources = inventory.getJSONObject("source_sha256");
            assertEquals(sha(srt.getBytes(java.nio.charset.StandardCharsets.UTF_8)), sources.getString("srt"));
            assertEquals(sha(transcript.getBytes(java.nio.charset.StandardCharsets.UTF_8)), sources.getString("json"));
            org.json.JSONArray cues = inventory.getJSONArray("objects");
            assertEquals(2, cues.length());
            assertEquals("cue", cues.getJSONObject(0).getString("kind"));
            assertEquals("srt:1@0.250-1.400", cues.getJSONObject(0).getString("locator"));
            assertEquals("离线第一句", cues.getJSONObject(0).getString("text"));
            assertEquals("srt:2@1.800-2.950", cues.getJSONObject(1).getString("locator"));
            assertEquals("再看第二句", cues.getJSONObject(1).getString("text"));

            pickSubtitlePair(displayName(srtUri), displayName(badUri));
            awaitStatus("字幕校验失败：SRT/JSON mismatch at cue 2");
            assertArrayEquals("failed invocation overwrote the accepted inventory", raw,
                    java.nio.file.Files.readAllBytes(report.toPath()));

            File executable = new File(app.getApplicationInfo().nativeLibraryDir, "libagentfactory.so");
            JSONObject receipt;
            try (InputStream in = new java.io.FileInputStream(executable)) {
                receipt = new JSONObject().put("source", "app subprocess from nativeLibraryDir")
                        .put("native_sha256", sha(in)).put("abi", android.os.Build.SUPPORTED_ABIS[0])
                        .put("uid", android.os.Process.myUid()).put("internet_allowed", false)
                        .put("airplane_mode", true).put("negative_case", "SRT/JSON mismatch at cue 2");
            }
            java.nio.file.Files.write(new File(app.getFilesDir(), "subtitle-native-receipt.json").toPath(),
                    receipt.toString(2).getBytes(java.nio.charset.StandardCharsets.UTF_8));
        } finally {
            resolver.delete(srtUri, null, null);
            resolver.delete(goodUri, null, null);
            resolver.delete(badUri, null, null);
        }
    }

    private void pickSubtitlePair(String srtName, String transcriptName) {
        click("import_subtitles");
        chooseDocument(srtName);
        awaitStatus("SRT 已选，请选择配套转录 JSON");
        click("import_transcript");
        chooseDocument(transcriptName);
    }

    private void chooseDocument(String name) {
        BySelector target = By.text(name);
        if (clickFresh(target, 6000)) return;
        if (clickFresh(By.desc("Show roots"), 2000)) {
            clickFresh(By.text("Downloads"), 3500);
        }
        assertTrue("fixture not visible in system picker: " + name, clickFresh(target, TIMEOUT));
    }

    private boolean clickFresh(BySelector selector, long timeout) {
        long deadline = SystemClock.uptimeMillis() + timeout;
        do {
            UiObject2 item = device.wait(Until.findObject(selector), Math.max(1, deadline - SystemClock.uptimeMillis()));
            if (item == null) return false;
            try {
                item.click();
                return true;
            } catch (StaleObjectException moved) {
                // A refresh replaced this accessibility node, not the actual file.
                SystemClock.sleep(100);
            }
        } while (SystemClock.uptimeMillis() < deadline);
        return false;
    }

    private String displayName(Uri uri) {
        try (Cursor c = resolver.query(uri, new String[]{MediaStore.Downloads.DISPLAY_NAME}, null, null, null)) {
            assertNotNull(c);
            assertTrue(c.moveToFirst());
            return c.getString(0);
        }
    }

    private Uri putDownload(String name, String mime, String text) throws Exception {
        ContentValues v = new ContentValues();
        v.put(MediaStore.Downloads.DISPLAY_NAME, name);
        v.put(MediaStore.Downloads.MIME_TYPE, mime);
        v.put(MediaStore.Downloads.RELATIVE_PATH, Environment.DIRECTORY_DOWNLOADS);
        v.put(MediaStore.Downloads.IS_PENDING, 1);
        Uri uri = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, v);
        assertNotNull(uri);
        try (OutputStream out = resolver.openOutputStream(uri)) {
            assertNotNull(out);
            out.write(text.getBytes(java.nio.charset.StandardCharsets.UTF_8));
        }
        v.clear();
        v.put(MediaStore.Downloads.IS_PENDING, 0);
        assertEquals(1, resolver.update(uri, v, null, null));
        return uri;
    }

    private static String sha(byte[] bytes) throws Exception {
        return sha(new java.io.ByteArrayInputStream(bytes));
    }

    private static String sha(InputStream in) throws Exception {
        java.security.MessageDigest hash = java.security.MessageDigest.getInstance("SHA-256");
        byte[] buf = new byte[32768];
        int n;
        while ((n = in.read(buf)) != -1) hash.update(buf, 0, n);
        StringBuilder hex = new StringBuilder(64);
        for (byte b : hash.digest()) hex.append(String.format(java.util.Locale.ROOT, "%02x", b & 0xff));
        return hex.toString();
    }

    private void click(String id) {
        UiObject2 v = device.wait(Until.findObject(By.res(app.getPackageName(), id).enabled(true)), TIMEOUT);
        assertNotNull("UI control unavailable: " + id, v);
        v.click();
    }

    private void awaitStatus(String text) {
        assertTrue("never reached actual UI state: " + text,
                device.wait(Until.hasObject(By.res(app.getPackageName(), "preview_status").text(text)), TIMEOUT));
    }

    private Uri fixture(String name) throws Exception {
        ContentValues v = new ContentValues();
        v.put(MediaStore.Downloads.DISPLAY_NAME, name);
        v.put(MediaStore.Downloads.MIME_TYPE, "video/mp4");
        v.put(MediaStore.Downloads.RELATIVE_PATH, Environment.DIRECTORY_DOWNLOADS);
        v.put(MediaStore.Downloads.IS_PENDING, 1);
        Uri uri = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, v);
        assertNotNull(uri);
        try (InputStream in = InstrumentationRegistry.getInstrumentation().getContext().getAssets().open("p0-source.mp4");
             OutputStream out = resolver.openOutputStream(uri)) { copy(in, out); }
        v.clear();
        v.put(MediaStore.Downloads.IS_PENDING, 0);
        assertEquals(1, resolver.update(uri, v, null, null));
        return uri;
    }

    private Set<Long> outputs() {
        Set<Long> ids = new HashSet<>();
        try (Cursor c = resolver.query(MediaStore.Video.Media.EXTERNAL_CONTENT_URI,
                new String[]{MediaStore.Video.Media._ID}, MediaStore.Video.Media.RELATIVE_PATH + " = ?",
                new String[]{"Movies/AgentFactory/"}, null)) {
            assertNotNull(c);
            while (c.moveToNext()) ids.add(c.getLong(0));
        }
        return ids;
    }

    private JSONObject inspect(Uri uri) throws Exception {
        JSONObject result = new JSONObject();
        MediaExtractor ex = new MediaExtractor();
        try {
            ex.setDataSource(app, uri, null);
            result.put("track_count", ex.getTrackCount());
            for (int i = 0; i < ex.getTrackCount(); i++) {
                MediaFormat f = ex.getTrackFormat(i);
                String mime = f.getString(MediaFormat.KEY_MIME);
                if (mime != null) result.put(mime.split("/")[0], mime);
            }
        } finally { ex.release(); }
        MediaMetadataRetriever mmr = new MediaMetadataRetriever();
        try {
            mmr.setDataSource(app, uri);
            result.put("duration_ms", Long.parseLong(mmr.extractMetadata(MediaMetadataRetriever.METADATA_KEY_DURATION)));
            android.graphics.Bitmap frame = mmr.getFrameAtTime(1000000, MediaMetadataRetriever.OPTION_CLOSEST);
            assertNotNull("unable to decode a frame at 1s", frame);
            assertEquals(320, frame.getWidth());
            assertEquals(240, frame.getHeight());
            frame.recycle();
        } finally { mmr.release(); }
        return result;
    }

    private static void copy(InputStream in, OutputStream out) throws Exception {
        assertNotNull(in); assertNotNull(out);
        byte[] buf = new byte[32768];
        int n;
        while ((n = in.read(buf)) != -1) out.write(buf, 0, n);
    }
}
