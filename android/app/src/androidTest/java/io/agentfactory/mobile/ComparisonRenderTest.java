package io.agentfactory.mobile;

import static org.junit.Assert.*;

import android.Manifest;
import android.content.Context;
import android.content.pm.PackageManager;
import android.os.Process;
import android.provider.Settings;

import androidx.media3.common.util.UnstableApi;
import androidx.media3.effect.DebugTraceUtil;
import androidx.media3.transformer.ExportResult;
import androidx.test.ext.junit.runners.AndroidJUnit4;
import androidx.test.platform.app.InstrumentationRegistry;

import org.json.JSONObject;
import org.junit.Test;
import org.junit.runner.RunWith;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;

@RunWith(AndroidJUnit4.class)
@UnstableApi
public final class ComparisonRenderTest {
    @Test public void rendersOnlyTheApprovedComparisonOnTheOfflineDevice() throws Exception {
        Context app = InstrumentationRegistry.getInstrumentation().getTargetContext();
        assertTrue(Process.myUid() >= 10000);
        assertEquals(PackageManager.PERMISSION_DENIED, app.checkSelfPermission(Manifest.permission.INTERNET));
        assertEquals(1, Settings.Global.getInt(app.getContentResolver(), Settings.Global.AIRPLANE_MODE_ON));
        File root = new File(app.getFilesDir(), "comparison-render-proof");
        assertTrue(root.mkdir());
        File input = new File(root, "comparison-input.mp4");
        try (InputStream in = asset("comparison-input.mp4"); OutputStream out = Files.newOutputStream(input.toPath())) {
            byte[] buf = new byte[65536];
            for (int n; (n = in.read(buf)) != -1;) out.write(buf, 0, n);
        }
        byte[] approved = bytes("comparison-plan.json");
        JSONObject proof = new JSONObject(new String(bytes("comparison-plan-proof.json"), StandardCharsets.UTF_8));
        assertEquals("owned-test-only", proof.getString("scope"));
        assertEquals("host-go", proof.getString("planner"));
        assertEquals("same_object_two_conditions", proof.getString("pattern"));
        assertEquals(proof.getString("source_sha256"), ComparisonRenderer.sourceSHA(input));
        assertEquals(proof.getString("raster_sha256"), ComparisonRenderer.sha(approved));

        JSONObject unsupported = new JSONObject(new String(approved, StandardCharsets.UTF_8));
        unsupported.getJSONArray("scenes").getJSONObject(0).put("dissolve_frames", 7);
        byte[] bad = unsupported.toString().getBytes(StandardCharsets.UTF_8);
        File forbidden = new File(root, "unsupported.mp4");
        try {
            ComparisonRenderer.export(app, input, bad, ComparisonRenderer.sha(bad), forbidden);
            fail("unsupported effects must not be rendered as a static fallback");
        } catch (IOException e) {
            assertTrue(e.getMessage().contains("Unexpected comparison raster fields"));
        }
        assertFalse(forbidden.exists());

        try {
            ComparisonRenderer.export(app, input, approved, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", forbidden);
            fail("a different render plan may not use the approved digest");
        } catch (IOException e) {
            assertTrue(e.getMessage().contains("unapproved"));
        }
        assertFalse(forbidden.exists());

        File output = new File(root, "comparison-output.mp4");
        ExportResult result;
        boolean traceWasEnabled = DebugTraceUtil.enableTracing;
        Throwable renderFailure = null;
        DebugTraceUtil.enableTracing = true;
        try {
            result = ComparisonRenderer.export(app, input, approved, proof.getString("raster_sha256"), output);
        } catch (Exception | Error error) {
            renderFailure = error;
            throw error;
        } finally {
            try {
                JSONObject trace = new JSONObject().put("scope", "owned-test-only")
                        .put("source_sha256", proof.getString("source_sha256"))
                        .put("raster_sha256", proof.getString("raster_sha256"))
                        .put("media3", new JSONObject(DebugTraceUtil.generateTraceSummary()));
                Files.write(new File(root, "device-trace.json").toPath(), trace.toString(2).getBytes(StandardCharsets.UTF_8));
            } catch (Exception traceFailure) {
                if (renderFailure == null) throw traceFailure;
                renderFailure.addSuppressed(traceFailure);
            } finally {
                DebugTraceUtil.reset();
                DebugTraceUtil.enableTracing = traceWasEnabled;
            }
        }
        assertTrue(output.length() > 0);
        assertEquals(192, result.videoFrameCount);
        assertEquals(ExportResult.CONVERSION_PROCESS_TRANSMUXED, result.audioConversionProcess);
        assertNotNull(result.videoEncoderName);
        JSONObject report = new JSONObject()
                .put("scope", "owned-test-only").put("renderer", "android-media3")
                .put("video_encoder", result.videoEncoderName).put("frames", result.videoFrameCount)
                .put("coded_width", result.width).put("coded_height", result.height)
                .put("rotation_degrees", ComparisonRenderer.outputRotation(output, result))
                .put("audio_conversion", "transmuxed").put("source_sha256", proof.getString("source_sha256"))
                .put("raster_sha256", proof.getString("raster_sha256"))
                .put("output_sha256", ComparisonRenderer.sourceSHA(output));
        Files.write(new File(root, "device-render.json").toPath(), report.toString(2).getBytes(StandardCharsets.UTF_8));
    }

    private static InputStream asset(String name) throws IOException {
        return InstrumentationRegistry.getInstrumentation().getContext().getAssets().open(name);
    }

    private static byte[] bytes(String name) throws IOException {
        try (InputStream in = asset(name); ByteArrayOutputStream out = new ByteArrayOutputStream()) {
            byte[] buf = new byte[16384];
            for (int n; (n = in.read(buf)) != -1;) out.write(buf, 0, n);
            return out.toByteArray();
        }
    }
}
