package io.agentfactory.mobile;

import static org.junit.Assert.*;

import android.content.Context;
import android.content.Intent;
import androidx.test.ext.junit.runners.AndroidJUnit4;
import androidx.test.platform.app.InstrumentationRegistry;
import androidx.test.uiautomator.By;
import androidx.test.uiautomator.UiDevice;
import androidx.test.uiautomator.UiObject2;
import androidx.test.uiautomator.Until;
import java.io.File;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import org.json.JSONObject;
import org.junit.Test;
import org.junit.runner.RunWith;

@RunWith(AndroidJUnit4.class)
public final class TemplateRelaunchTest {
    static final String READY = "模板与口播的离线识别音频已就绪：synthetic-fixture@1。需要同源转录才能规划，未生成成片。";

    // Run in a second instrumentation process, after force-stop of the first.
    @Test public void restoresCompletedJobWithoutExternalSourceOrReencoding() throws Exception {
        Context app = InstrumentationRegistry.getInstrumentation().getTargetContext();
        UiDevice device = UiDevice.getInstance(InstrumentationRegistry.getInstrumentation());
        File receipt = new File(app.getFilesDir(), "template-preflight.json");
        byte[] before = Files.readAllBytes(receipt.toPath());
        JSONObject saved = new JSONObject(new String(before, StandardCharsets.UTF_8));
        assertEquals("source_pcm_verified", saved.getString("stage"));
        File root = new File(new File(app.getFilesDir(), "template-preflights"), saved.getString("job"));
        File audio = new File(root, "source-asr.wav");
        long written = audio.lastModified();
        assertTrue("prior PCM should be retained", written > 0);
        byte[] pcm = Files.readAllBytes(audio.toPath());

        Intent launch = app.getPackageManager().getLaunchIntentForPackage(app.getPackageName());
        assertNotNull(launch);
        app.startActivity(launch.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK));
        UiObject2 templates = device.wait(Until.findObject(By.res(app.getPackageName(), "open_template_job")), 30000);
        assertNotNull("template jobs must remain accessible without decoded source preview", templates);
        templates.click();
        assertTrue("real UI should restore ready PCM from private files",
                device.wait(Until.hasObject(By.res(app.getPackageName(), "template_status").text("上次任务：" + READY)), 30000));
        assertArrayEquals(before, Files.readAllBytes(receipt.toPath()));
        assertEquals("reopen must not regenerate the WAV", written, audio.lastModified());
        assertArrayEquals(pcm, Files.readAllBytes(audio.toPath()));
    }
}
