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
import android.os.SystemClock;
import android.provider.MediaStore;
import androidx.test.ext.junit.runners.AndroidJUnit4;
import androidx.test.platform.app.InstrumentationRegistry;
import androidx.test.uiautomator.By;
import androidx.test.uiautomator.BySelector;
import androidx.test.uiautomator.StaleObjectException;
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
            android.app.Instrumentation instrumentation = InstrumentationRegistry.getInstrumentation();
            android.app.Activity initialActivity = instrumentation.startActivitySync(
                    launch.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK));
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
            // A recreated Activity must restore the selected document and its durable read grant.
            Intent relaunch = app.getPackageManager().getLaunchIntentForPackage(app.getPackageName());
            assertNotNull(relaunch);
            android.app.Activity restored = instrumentation.startActivitySync(
                    relaunch.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK));
            assertNotSame("the document must survive Activity recreation", initialActivity, restored);
            instrumentation.waitForIdleSync();
            awaitStatus("导入视频已出画");
            assertTrue("recreated Activity never exposed the audio control",
                    clickFresh(By.res(app.getPackageName(), "prepare_audio").enabled(true), TIMEOUT));
            awaitStatus("离线识别音频已就绪");
            File wave = new File(app.getFilesDir(), "asr-input.wav");
            assertTrue("no decoded WAV", wave.length() > 44);
            try (InputStream original = InstrumentationRegistry.getInstrumentation().getContext().getAssets().open("p0-source.mp4");
                 InputStream selected = resolver.openInputStream(input)) {
                assertEquals("audio preparation changed the input document", sha(original), sha(selected));
            }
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

        String srtName = "AF-P0-subtitle.srt";
        String okName = "AF-P0-transcript-valid.json";
        String badName = "AF-P0-transcript-mismatch.json";
        byte[] srt = subtitleAsset(srtName);
        byte[] transcript = subtitleAsset(okName);
        File report = new File(app.getFilesDir(), "subtitle-inventory.json");
        assertFalse("test requires a fresh app installation", report.exists());
        Intent launch = app.getPackageManager().getLaunchIntentForPackage(app.getPackageName());
        assertNotNull(launch);
        app.startActivity(launch.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK));
        pickSubtitlePair(srtName, okName);
        awaitStatus("字幕校验通过：2 条");
        byte[] raw = java.nio.file.Files.readAllBytes(report.toPath());
        JSONObject inventory = new JSONObject(new String(raw, java.nio.charset.StandardCharsets.UTF_8));
        JSONObject sources = inventory.getJSONObject("source_sha256");
        assertEquals(sha(srt), sources.getString("srt"));
        assertEquals(sha(transcript), sources.getString("json"));
        org.json.JSONArray cues = inventory.getJSONArray("objects");
        assertEquals(2, cues.length());
        assertEquals("cue", cues.getJSONObject(0).getString("kind"));
        assertEquals("srt:1@0.250-1.400", cues.getJSONObject(0).getString("locator"));
        assertEquals("离线第一句", cues.getJSONObject(0).getString("text"));
        assertEquals("srt:2@1.800-2.950", cues.getJSONObject(1).getString("locator"));
        assertEquals("再看第二句", cues.getJSONObject(1).getString("text"));

        pickSubtitlePair(srtName, badName);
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
    }

    @Test public void offlineAudioStereoAndMissingTrack() throws Exception {
        Uri stereo = fixture("AF-P0-stereo-" + UUID.randomUUID() + ".mp4", "p0-stereo.mp4");
        Uri silent = null;
        File wave = new File(app.getFilesDir(), "asr-stereo.wav");
        try {
            long samples = OfflineAudio.prepare(app, stereo, wave);
            assertEquals(48000, samples, 2400);
            byte[] accepted = java.nio.file.Files.readAllBytes(wave.toPath());
            assertEquals(44 + 2 * samples, accepted.length);
            silent = fixture("AF-P0-silent-" + UUID.randomUUID() + ".mp4", "p0-silent.mp4");
            try {
                OfflineAudio.prepare(app, silent, wave);
                fail("video with no audio track was accepted");
            } catch (java.io.IOException expected) {
                assertEquals("素材没有音轨", expected.getMessage());
            }
            assertArrayEquals("failed conversion overwrote previous WAV", accepted,
                    java.nio.file.Files.readAllBytes(wave.toPath()));
            assertFalse("unfinished atomic temporary WAV remains", new File(wave.getPath() + ".new").exists());
        } finally {
            resolver.delete(stereo, null, null);
            if (silent != null) resolver.delete(silent, null, null);
        }
    }

    private final java.util.concurrent.atomic.AtomicReference<String> nativeTemplateError =
            new java.util.concurrent.atomic.AtomicReference<>("");

    @Test public void templatePreflightUsesPinnedRuleAndRealMediaOffline() throws Exception {
        String name = "AF-Template-Source-" + UUID.randomUUID();
        Uri original = fixture(name + ".mp4");
        TemplatePreparation.nativeDiagnostic = nativeTemplateError::set;
        try {
            Intent launch = app.getPackageManager().getLaunchIntentForPackage(app.getPackageName());
            assertNotNull(launch);
            app.startActivity(launch.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK));
            click("import_video");
            UiObject2 file = device.wait(Until.findObject(By.textContains(name)), TIMEOUT);
            assertNotNull("test video not visible in the real picker", file);
            file.click();
            awaitStatus("导入视频已出画");
            click("open_template_job");
            awaitTemplate("请选择冻结模板库");
            UiObject2 pin = device.findObject(By.res(app.getPackageName(), "template_pin"));
            assertNotNull(pin);
            pin.setText("1111111111111111111111111111111111111111111111111111111111111111");
            click("import_template_release");
            chooseDocument("AF-test-template.sqlite");
            awaitTemplate("预检未通过：发布清单 SHA-256 不匹配");
            File receipt = new File(app.getFilesDir(), "template-preflight.json");
            assertFalse("bad release pin must not publish a receipt", receipt.exists());

            String expectedPin = new String(subtitleAsset("AF-test-template.pin"),
                    java.nio.charset.StandardCharsets.UTF_8).trim();
            pin = device.findObject(By.res(app.getPackageName(), "template_pin"));
            assertNotNull(pin);
            pin.setText(expectedPin);
            click("import_template_release");
            chooseDocument("AF-test-template.sqlite");
            awaitTemplate("模板库已验证，请选择版本");
            click("prepare_template_job");
            String expected = TemplateRelaunchTest.READY;
            awaitTemplate(expected);

            JSONObject ack = readJSONObject(receipt);
            assertEquals(expectedPin, ack.getString("release_sha256"));
            assertEquals("synthetic-fixture@1", ack.getString("template"));
            assertEquals("source_pcm_verified", ack.getString("stage"));
            assertEquals("blocked_native_transcription_rendering", ack.getString("status"));
            assertEquals(3000, ack.getLong("duration_ms"), 120);
            assertEquals(sha(subtitleAsset("p0-source.mp4")), ack.getString("source_sha256"));
            assertFalse("preflight cannot claim an MP4 output", ack.has("final_video"));
            File job = new File(new File(app.getFilesDir(), "template-preflights"), ack.getString("job"));
            File skill = new File(job, "workflow-skill.json");
            byte[] skillBytes = java.nio.file.Files.readAllBytes(skill.toPath());
            assertEquals(ack.getString("skill_sha256"), sha(skillBytes));
            JSONObject compiled = new JSONObject(new String(skillBytes, java.nio.charset.StandardCharsets.UTF_8));
            assertEquals(ack.getString("rule_sha256"), compiled.getString("rule_sha256"));
            assertEquals("agentfactory.video-template-workflow/v1", compiled.getString("schema"));
            File wav = new File(job, "source-asr.wav");
            byte[] decoded = java.nio.file.Files.readAllBytes(wav.toPath());
            JSONObject pcm = ack.getJSONObject("source_audio");
            assertEquals(ack.getString("source_sha256"), pcm.getString("source_sha256"));
            assertEquals(16000, pcm.getInt("sample_rate_hz"));
            assertEquals(1, pcm.getInt("channels"));
            assertEquals(16, pcm.getInt("bits_per_sample"));
            assertEquals(44 + pcm.getLong("samples") * 2, decoded.length);
            assertEquals(sha(decoded), pcm.getString("sha256"));
            // An old request cannot use a different active job's verified WAV.
            try {
                TemplatePreparation.prepareAudio(app, "job-0", new TemplatePreparation.CommitGate());
                fail("a different job ID must not resume this job");
            } catch (java.io.IOException e) {
                assertTrue(e.getMessage().contains("任务已切换"));
            }

            reopenTemplate();
            awaitTemplate("上次任务：" + expected);
            assertEquals(pcm.getString("sha256"), readJSONObject(receipt)
                    .getJSONObject("source_audio").getString("sha256"));

            // Change a PCM sample without breaking the WAV header or file length.
            try (java.io.RandomAccessFile out = new java.io.RandomAccessFile(wav, "rw")) {
                out.seek(3000);
                out.write(decoded[3000] ^ 0x40);
            }
            reopenTemplate();
            awaitTemplate("上次任务：模板与口播已校验：synthetic-fixture@1。同一原片的离线识别音频尚未就绪。");
            JSONObject downgraded = readJSONObject(receipt);
            assertEquals(ack.getString("job"), downgraded.getString("job"));
            assertEquals("template_and_source_verified", downgraded.getString("stage"));
            assertFalse("bad WAV must not keep ready evidence", downgraded.has("source_audio"));

            // A cancelled publication cannot mark real decoded bytes ready,
            // even if its worker reaches the receipt write without interruption.
            TemplatePreparation.CommitGate cancelled = new TemplatePreparation.CommitGate();
            assertTrue(cancelled.cancel());
            try {
                TemplatePreparation.prepareAudio(app, ack.getString("job"), cancelled);
                fail("cancelled audio must not publish a receipt");
            } catch (InterruptedException expectedCancellation) {
                assertFalse("cancelled job produced a reusable WAV", wav.exists());
            }
            assertEquals(downgraded.toString(), readJSONObject(receipt).toString());

            click("resume_template_audio");
            awaitTemplate(expected);
            JSONObject resumed = readJSONObject(receipt);
            assertEquals(ack.getString("job"), resumed.getString("job"));
            assertEquals(ack.getString("source_sha256"), resumed.getString("source_sha256"));
            assertEquals(ack.getString("skill_sha256"), resumed.getString("skill_sha256"));
            assertEquals(pcm.getString("sha256"), resumed.getJSONObject("source_audio").getString("sha256"));
            assertArrayEquals(decoded, java.nio.file.Files.readAllBytes(wav.toPath()));

            File savedSource = new File(job, "source.mp4");
            byte[] sourceBytes = subtitleAsset("p0-source.mp4");
            try {
                try (java.io.RandomAccessFile out = new java.io.RandomAccessFile(savedSource, "rw")) {
                    out.seek(0);
                    out.write(sourceBytes[0] ^ 1);
                }
                reopenTemplate();
                awaitTemplate("预检未通过：已保存的预检证据缺失或被修改");
                assertNull(device.findObject(By.res(app.getPackageName(), "resume_template_audio")));
            } finally {
                java.nio.file.Files.write(savedSource.toPath(), sourceBytes);
            }
            reopenTemplate();
            awaitTemplate("上次任务：" + expected);
        } finally {
            TemplatePreparation.nativeDiagnostic = null;
            resolver.delete(original, null, null);
        }
    }

    private void reopenTemplate() {
        device.pressBack();
        click("open_template_job");
    }

    private static JSONObject readJSONObject(File file) throws Exception {
        return new JSONObject(new String(java.nio.file.Files.readAllBytes(file.toPath()),
                java.nio.charset.StandardCharsets.UTF_8));
    }

    private void awaitTemplate(String wanted) {
        awaitTemplate(wanted, true);
    }

    private void awaitTemplate(String wanted, boolean exact) {
        BySelector label = By.res(app.getPackageName(), "template_status");
        BySelector matching = exact ? By.res(app.getPackageName(), "template_status").text(wanted)
                : By.res(app.getPackageName(), "template_status").textStartsWith(wanted);
        if (!device.wait(Until.hasObject(matching), TIMEOUT)) {
            UiObject2 actual = device.findObject(label);
            fail("expected template state " + wanted + ", got " + (actual == null ? "no template status" : actual.getText())
                    + "; native synthetic test diagnostic: " + nativeTemplateError.get());
        }
    }

    private void pickSubtitlePair(String srtName, String transcriptName) throws Exception {
        click("import_subtitles");
        chooseDocument(srtName);
        awaitStatus("SRT 已选，请选择配套转录 JSON");
        click("import_transcript");
        chooseDocument(transcriptName);
    }

    private void chooseDocument(String name) throws Exception {
        BySelector target = By.text(name);
        if (clickFresh(target, 6000)) return;
        if (clickFresh(By.desc("Show roots"), 2000)) {
            clickFresh(By.text("Downloads"), 3500);
        }
        if (!clickFresh(target, TIMEOUT)) {
            device.dumpWindowHierarchy(new File(app.getFilesDir(), "picker-failure.xml"));
            fail("fixture not visible in system picker: " + name);
        }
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

    private byte[] subtitleAsset(String name) throws Exception {
        try (InputStream in = InstrumentationRegistry.getInstrumentation().getContext().getAssets().open(name);
             java.io.ByteArrayOutputStream out = new java.io.ByteArrayOutputStream()) {
            copy(in, out);
            return out.toByteArray();
        }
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
        if (!device.wait(Until.hasObject(By.res(app.getPackageName(), "preview_status").text(text)), TIMEOUT)) {
            UiObject2 actual = device.findObject(By.res(app.getPackageName(), "preview_status"));
            fail("expected UI state " + text + ", got " + (actual == null ? "no app status" : actual.getText()));
        }
    }

    private Uri fixture(String name) throws Exception {
        return fixture(name, "p0-source.mp4");
    }

    private Uri fixture(String name, String asset) throws Exception {
        ContentValues v = new ContentValues();
        v.put(MediaStore.Downloads.DISPLAY_NAME, name);
        v.put(MediaStore.Downloads.MIME_TYPE, "video/mp4");
        v.put(MediaStore.Downloads.RELATIVE_PATH, Environment.DIRECTORY_DOWNLOADS);
        v.put(MediaStore.Downloads.IS_PENDING, 1);
        Uri uri = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, v);
        assertNotNull(uri);
        try (InputStream in = InstrumentationRegistry.getInstrumentation().getContext().getAssets().open(asset);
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
