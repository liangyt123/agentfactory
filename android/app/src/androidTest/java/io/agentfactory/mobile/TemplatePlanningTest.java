package io.agentfactory.mobile;

import static org.junit.Assert.*;

import android.Manifest;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.media.MediaExtractor;
import android.media.MediaFormat;
import android.net.Uri;
import android.os.Process;
import android.provider.Settings;

import androidx.test.ext.junit.runners.AndroidJUnit4;
import androidx.test.platform.app.InstrumentationRegistry;
import androidx.test.uiautomator.By;
import androidx.test.uiautomator.UiDevice;
import androidx.test.uiautomator.UiObject2;
import androidx.test.uiautomator.Until;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;
import org.junit.runner.RunWith;

import java.io.File;
import java.io.IOException;
import java.io.InputStream;
import java.io.RandomAccessFile;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.StandardCopyOption;
import java.util.concurrent.atomic.AtomicReference;

@RunWith(AndroidJUnit4.class)
public final class TemplatePlanningTest {
    private static final String READY = "本机基础计划已就绪：synthetic-fixture@1。尚未渲染，未生成成片。";

    @Test public void makesAPlanWithRealOfflineGoOnlyForBoundTimedSpeech() throws Exception {
        Context app = context();
        assertTrue(Process.myUid() >= 10000);
        assertEquals(PackageManager.PERMISSION_DENIED, app.checkSelfPermission(Manifest.permission.INTERNET));
        assertEquals(1, Settings.Global.getInt(app.getContentResolver(), Settings.Global.AIRPLANE_MODE_ON));
        TemplatePreparation.Catalog library = TemplatePreparation.restoreRelease(app);
        assertNotNull(library);
        File sample = new File(app.getCacheDir(), "planning-fixture.mp4");
        try (InputStream asset = InstrumentationRegistry.getInstrumentation().getContext()
                .getAssets().open("comparison-input.mp4")) {
            Files.copy(asset, sample.toPath(), StandardCopyOption.REPLACE_EXISTING);
        }
        try {
            JSONObject staged = TemplatePreparation.prepare(app, library, 0, Uri.fromFile(sample), gate());
            String job = staged.getString("job");
            JSONObject audio = TemplatePreparation.prepareAudio(app, job, gate());
            File checkpoint = receipt(app);
            File folder = folder(app, job);
            File input = new File(folder, "source-speech.json");
            byte[] before = Files.readAllBytes(checkpoint.toPath());
            assertEquals("source_pcm_verified", audio.getString("stage"));
            reject(app, job, null, "缺少同一原片");
            assertArrayEquals(before, Files.readAllBytes(checkpoint.toPath()));
            open(app);
            assertTrue(device().wait(Until.hasObject(By.res(app.getPackageName(), "template_status")
                    .textContains("需要同源转录才能规划")), 30000));
            assertNull(device().findObject(By.res(app.getPackageName(), "resume_template_audio")));

            // The playback test's owned source is reused. Only the test APK
            // stamps authored cue times into this private, already bound job.
            JSONObject good = fixtureSpeech(audio, durationMs(sample));
            JSONObject wrong = new JSONObject(good.toString()).put("pcm_sha256",
                    "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa");
            write(input, wrong);
            reject(app, job, "missing or unrelated", "本机计划没有通过验证");
            wrong = new JSONObject(good.toString()).put("job", "job-0");
            write(input, wrong);
            reject(app, job, "missing or unrelated", "本机计划没有通过验证");
            wrong = new JSONObject(good.toString());
            wrong.getJSONObject("speech").getJSONArray("segments").getJSONObject(0).put("end", 9.0);
            write(input, wrong);
            reject(app, job, "invalid ASR segment time", "本机计划没有通过验证");
            write(input, good);
            File source = new File(folder, "source.mp4");
            try {
                try (RandomAccessFile out = new RandomAccessFile(source, "rw")) {
                    out.seek(out.length() - 1);
                    int end = out.read();
                    out.seek(out.length() - 1);
                    out.write(end ^ 1);
                }
                reject(app, job, null, "证据缺失或被修改");
            } finally {
                Files.copy(sample.toPath(), source.toPath(), StandardCopyOption.REPLACE_EXISTING);
            }
            assertArrayEquals(before, Files.readAllBytes(checkpoint.toPath()));

            open(app);
            UiObject2 action = device().wait(Until.findObject(By.res(app.getPackageName(), "resume_template_audio")
                    .text("生成本机基础计划").enabled(true)), 30000);
            assertNotNull("real planning action unavailable", action);
            action.click();
            if (!device().wait(Until.hasObject(By.res(app.getPackageName(), "template_status").text(READY)), 30000)) {
                UiObject2 current = device().findObject(By.res(app.getPackageName(), "template_status"));
                fail("planner result not published: " + (current == null ? "no status" : current.getText()));
            }
            JSONObject saved = json(checkpoint);
            assertEquals(job, saved.getString("job"));
            assertPlan(app, saved);
        } finally {
            Files.deleteIfExists(sample.toPath());
        }
    }

    @Test public void restoresTheSamePlanAfterForceStop() throws Exception {
        Context app = context();
        File receipt = receipt(app);
        byte[] before = Files.readAllBytes(receipt.toPath());
        JSONObject saved = json(receipt);
        File plan = assertPlan(app, saved);
        long written = plan.lastModified();
        open(app);
        assertTrue(device().wait(Until.hasObject(By.res(app.getPackageName(), "template_status")
                .text("上次任务：" + READY)), 30000));
        byte[] priorPlan = Files.readAllBytes(plan.toPath());
        TemplatePreparation.preparePlan(app, saved.getString("job"), gate());
        assertArrayEquals(before, Files.readAllBytes(receipt.toPath()));
        assertArrayEquals(priorPlan, Files.readAllBytes(plan.toPath()));
        assertEquals(written, plan.lastModified());
    }

    private static File assertPlan(Context app, JSONObject saved) throws Exception {
        assertEquals("base_editing_plan_verified", saved.getString("stage"));
        assertEquals("blocked_native_transcription_rendering", saved.getString("status"));
        JSONObject binding = saved.getJSONObject("planning");
        assertEquals(saved.getString("release_sha256"), binding.getString("release_sha256"));
        assertEquals(saved.getString("rule_sha256"), binding.getString("rule_sha256"));
        assertEquals(saved.getString("source_sha256"), binding.getString("source_sha256"));
        assertEquals(saved.getJSONObject("source_audio").getString("sha256"), binding.getString("pcm_sha256"));
        File folder = folder(app, saved.getString("job"));
        assertEquals(ComparisonRenderer.sha(Files.readAllBytes(new File(folder, "source-speech.json").toPath())),
                binding.getString("speech_sha256"));
        File plan = new File(new File(folder, "cas"), binding.getString("plan_sha256"));
        assertEquals(ComparisonRenderer.sha(Files.readAllBytes(plan.toPath())), binding.getString("plan_sha256"));
        JSONObject timeline = json(plan).getJSONObject("plan");
        assertEquals(saved.getString("source_sha256"), timeline.getString("source_sha256"));
        assertEquals(192, timeline.getInt("frames"));
        assertEquals(30, timeline.getInt("fps"));
        assertFalse(timeline.has("scene_program"));
        JSONArray captions = timeline.getJSONArray("captions");
        assertEquals(2, captions.length());
        assertCue(captions.getJSONObject(0), 6, 24, "口播时间轴");
        assertCue(captions.getJSONObject(1), 36, 63, "基础计划验证");
        return plan;
    }

    private static void assertCue(JSONObject cue, int start, int end, String text) throws Exception {
        assertEquals(start, cue.getInt("start_frame"));
        assertEquals(end, cue.getInt("end_frame"));
        assertEquals(text, cue.getString("text"));
    }

    private static JSONObject fixtureSpeech(JSONObject receipt, long durationMs) throws Exception {
        return new JSONObject().put("schema", "agentfactory.android-timed-speech/v1")
                .put("job", receipt.getString("job")).put("source_sha256", receipt.getString("source_sha256"))
                .put("pcm_sha256", receipt.getJSONObject("source_audio").getString("sha256"))
                .put("speech", new JSONObject().put("schema_version", "agentfactory.asr/v1")
                        .put("source_sha256", receipt.getString("source_sha256")).put("provider", "fixture-only")
                        .put("model", "authored-timing").put("language", "zh").put("duration_ms", durationMs)
                        .put("segments", new JSONArray().put(segment(0.2, 0.8, "口播时间轴"))
                                .put(segment(1.2, 2.1, "基础计划验证"))));
    }

    private static JSONObject segment(double start, double end, String text) throws Exception {
        return new JSONObject().put("start", start).put("end", end).put("text", text)
                .put("words", new JSONArray().put(new JSONObject().put("start", start).put("end", end)
                        .put("text", text).put("probability", 1)));
    }

    private static long durationMs(File sample) throws Exception {
        MediaExtractor ex = new MediaExtractor();
        try {
            ex.setDataSource(sample.getPath());
            long duration = 0;
            for (int i = 0; i < ex.getTrackCount(); i++) {
                duration = Math.max(duration, ex.getTrackFormat(i).getLong(MediaFormat.KEY_DURATION));
            }
            return (duration + 999) / 1000;
        } finally {
            ex.release();
        }
    }

    private static void reject(Context app, String job, String nativeMessage, String message) throws Exception {
        AtomicReference<String> diagnostic = new AtomicReference<>();
        TemplatePreparation.nativeDiagnostic = diagnostic::set;
        try {
            TemplatePreparation.preparePlan(app, job, gate());
            fail("invalid planning evidence was accepted");
        } catch (IOException expected) {
            assertTrue(expected.toString(), expected.getMessage().contains(message));
            if (nativeMessage != null) assertTrue("native error: " + diagnostic.get(),
                    diagnostic.get() != null && diagnostic.get().contains(nativeMessage));
        } finally {
            TemplatePreparation.nativeDiagnostic = null;
        }
    }

    private static void open(Context app) {
        InstrumentationRegistry.getInstrumentation().startActivitySync(new Intent(app, TemplateActivity.class)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK));
    }

    private static Context context() { return InstrumentationRegistry.getInstrumentation().getTargetContext(); }
    private static UiDevice device() { return UiDevice.getInstance(InstrumentationRegistry.getInstrumentation()); }
    private static TemplatePreparation.CommitGate gate() { return new TemplatePreparation.CommitGate(); }
    private static File receipt(Context app) { return new File(app.getFilesDir(), "template-preflight.json"); }
    private static File folder(Context app, String job) {
        return new File(new File(app.getFilesDir(), "template-preflights"), job);
    }
    private static JSONObject json(File file) throws Exception {
        return new JSONObject(new String(Files.readAllBytes(file.toPath()), StandardCharsets.UTF_8));
    }
    private static void write(File file, JSONObject value) throws Exception {
        Files.write(file.toPath(), value.toString().getBytes(StandardCharsets.UTF_8));
    }
}
