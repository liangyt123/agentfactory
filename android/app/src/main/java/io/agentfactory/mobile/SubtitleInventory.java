package io.agentfactory.mobile;

import android.content.ContentResolver;
import android.content.Context;
import android.net.Uri;
import android.util.AtomicFile;
import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.util.concurrent.TimeUnit;
import org.json.JSONArray;
import org.json.JSONObject;

/** Invokes the actual AgentFactory CLI installed by the APK. */
final class SubtitleInventory {
    private static final int MAX_INPUT = 1 << 20;
    private static final int MAX_RESULT = 8 << 20;

    private SubtitleInventory() {}

    static int run(Context context, Uri subtitles, Uri transcript) throws Exception {
        File executable = new File(context.getApplicationInfo().nativeLibraryDir, "libagentfactory.so");
        if (!executable.isFile() || !executable.canExecute()) {
            throw new IOException("APK 未安装当前设备架构的 AgentFactory 运行文件");
        }
        File work = Files.createTempDirectory(context.getCacheDir().toPath(), "af-subtitles-").toFile();
        File srt = new File(work, "input.srt");
        File json = new File(work, "transcript.json");
        File stdout = new File(work, "inventory.json");
        File stderr = new File(work, "error.txt");
        Process child = null;
        try {
            ContentResolver resolver = context.getContentResolver();
            importFile(resolver, subtitles, srt);
            importFile(resolver, transcript, json);
            ProcessBuilder invocation = new ProcessBuilder(executable.getAbsolutePath(),
                    "-srt", srt.getAbsolutePath(), "-json", json.getAbsolutePath())
                    .directory(work).redirectOutput(stdout).redirectError(stderr);
            invocation.environment().remove("AF_FFMPEG_BIN");
            invocation.environment().put("HOME", work.getAbsolutePath());
            invocation.environment().put("TMPDIR", work.getAbsolutePath());
            child = invocation.start();
            child.getOutputStream().close();
            if (!child.waitFor(20, TimeUnit.SECONDS)) {
                throw new IOException("AgentFactory 字幕校验超时");
            }
            if (child.exitValue() != 0) {
                String error = stderr.length() > 2048 ? "" : new String(Files.readAllBytes(stderr.toPath()), StandardCharsets.UTF_8).trim();
                throw new IOException(error.isEmpty() ? "AgentFactory 退出码 " + child.exitValue() : error);
            }
            if (stdout.length() <= 0 || stdout.length() > MAX_RESULT) {
                throw new IOException("AgentFactory 未返回有效大小的清单");
            }
            byte[] raw = Files.readAllBytes(stdout.toPath());
            JSONObject inventory = new JSONObject(new String(raw, StandardCharsets.UTF_8));
            JSONArray cues = inventory.getJSONArray("objects");
            JSONObject hashes = inventory.getJSONObject("source_sha256");
            if (cues.length() == 0 || !hashes.getString("srt").matches("[a-f0-9]{64}")
                    || !hashes.getString("json").matches("[a-f0-9]{64}")) {
                throw new IOException("AgentFactory 未返回有效的来源凭证");
            }
            AtomicFile result = new AtomicFile(new File(context.getFilesDir(), "subtitle-inventory.json"));
            FileOutputStream out = result.startWrite();
            try {
                out.write(raw);
                result.finishWrite(out);
            } catch (IOException e) {
                result.failWrite(out);
                throw e;
            }
            return cues.length();
        } finally {
            if (child != null && child.isAlive()) {
                child.destroyForcibly();
                child.waitFor(1, TimeUnit.SECONDS);
            }
            srt.delete();
            json.delete();
            stdout.delete();
            stderr.delete();
            work.delete();
        }
    }

    private static void importFile(ContentResolver resolver, Uri uri, File path) throws IOException {
        try (InputStream in = resolver.openInputStream(uri); FileOutputStream out = new FileOutputStream(path)) {
            if (in == null) throw new IOException("无法打开字幕文件");
            byte[] buf = new byte[16384];
            int n, total = 0;
            while ((n = in.read(buf)) != -1) {
                total += n;
                if (total > MAX_INPUT) throw new IOException("字幕文件超过 1 MiB");
                out.write(buf, 0, n);
            }
            if (total == 0) throw new IOException("字幕文件为空");
        }
    }
}
