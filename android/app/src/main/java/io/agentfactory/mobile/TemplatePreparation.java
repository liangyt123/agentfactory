package io.agentfactory.mobile;

import android.content.Context;
import android.media.MediaExtractor;
import android.media.MediaFormat;
import android.net.Uri;
import android.util.AtomicFile;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.security.MessageDigest;
import java.util.Arrays;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicInteger;

final class TemplatePreparation {
    static final String BLOCKED = "blocked_native_transcription_rendering";
    static final String TEMPLATE_VERIFIED = "template_and_source_verified";
    static final String AUDIO_VERIFIED = "source_pcm_verified";
    static final String PLAN_VERIFIED = "base_editing_plan_verified";
    private static final String SPEECH_FILE = "source-speech.json";
    private static final long SPEECH_LIMIT = 1L << 20;
    private static final String AUDIO_FILE = "source-asr.wav";
    private static final long DB_LIMIT = 32L << 20;
    private static final long SOURCE_LIMIT = 512L << 20;

    // No observer is installed by the application. Instrumentation uses it on synthetic inputs.
    static volatile java.util.function.Consumer<String> nativeDiagnostic;

    static final class Catalog {
        final File db;
        final String pin;
        final JSONArray entries;

        Catalog(File db, String pin, JSONArray entries) {
            this.db = db;
            this.pin = pin;
            this.entries = entries;
        }
    }

    private TemplatePreparation() {}

    // Cancellation and starting an atomic receipt write have one order.
    static final class CommitGate {
        private static final int RUNNING = 0, CANCELLED = 1, COMMITTING = 2;
        private final AtomicInteger state = new AtomicInteger(RUNNING);

        boolean cancel() {
            return state.compareAndSet(RUNNING, CANCELLED);
        }

        void commit(AtomicFile file, JSONObject value) throws Exception {
            interrupted();
            if (!state.compareAndSet(RUNNING, COMMITTING)) throw new InterruptedException("已取消");
            write(file, value);
        }
    }

    static Catalog importRelease(Context ctx, Uri source, String pin, CommitGate gate) throws Exception {
        requireHash(pin);
        File root = directory(ctx, "template-releases");
        File folder = Files.createTempDirectory(root.toPath(), "release-").toFile();
        File db = new File(folder, "release.sqlite");
        boolean saved = false;
        try {
            copy(ctx, source, db, DB_LIMIT);
            Catalog result = catalog(ctx, db, pin);
            gate.commit(state(ctx, "template-library.json"),
                    new JSONObject().put("directory", folder.getName()).put("release_sha256", pin));
            saved = true;
            return result;
        } finally {
            if (!saved) {
                Files.deleteIfExists(db.toPath());
                Files.deleteIfExists(folder.toPath());
            }
        }
    }

    static Catalog restoreRelease(Context ctx) throws Exception {
        AtomicFile current = state(ctx, "template-library.json");
        if (!current.getBaseFile().isFile()) return null;
        JSONObject rec = new JSONObject(new String(current.readFully(), StandardCharsets.UTF_8));
        String dir = rec.getString("directory");
        String pin = rec.getString("release_sha256");
        requireHash(pin);
        if (!dir.matches("release-[0-9]+")) throw new IOException("未知的模板目录");
        File db = new File(new File(directory(ctx, "template-releases"), dir), "release.sqlite");
        return catalog(ctx, db, pin);
    }

    static synchronized JSONObject prepare(Context ctx, Catalog catalog, int selection, Uri input, CommitGate gate) throws Exception {
        JSONObject version = catalog.entries.getJSONObject(selection);
        String selector = version.getString("selector");
        String rule = version.getString("typed_rule_sha256");
        String profile = version.getString("production_profile_sha256");
        requireHash(rule);
        requireHash(profile);
        File root = Files.createTempDirectory(directory(ctx, "template-preflights").toPath(), "job-").toFile();
        File media = new File(root, "source.mp4");
        File cas = new File(root, "cas");
        boolean committed = false;
        try {
            String source = copy(ctx, input, media, SOURCE_LIMIT);
            long duration = durationWithAudio(media);
            JSONObject skill = run(ctx, "template-workflow-skill", "-template-rule-db", catalog.db.getPath(),
                    "-template-release-sha256", catalog.pin, "-template-rule", selector,
                    "-artifacts", cas.getPath());
            if (!"agentfactory.video-template-workflow/v1".equals(skill.getString("schema"))
                    || !selector.equals(skill.getString("template")) || !rule.equals(skill.getString("rule_sha256"))
                    || !profile.equals(hash(new File(cas, profile)))) {
                throw new IOException("Skill 或模板证据与发布版本不一致");
            }
            write(new AtomicFile(new File(root, "workflow-skill.json")), skill);
            JSONObject receipt = new JSONObject().put("schema", "agentfactory.android-template-preflight/v1")
                    .put("job", root.getName()).put("stage", TEMPLATE_VERIFIED)
                    .put("status", BLOCKED).put("template", selector).put("release_sha256", catalog.pin)
                    .put("rule_sha256", rule).put("profile_sha256", profile)
                    .put("source_sha256", source).put("duration_ms", duration)
                    .put("skill_sha256", hash(new File(root, "workflow-skill.json")));
            gate.commit(state(ctx, "template-preflight.json"), receipt);
            committed = true;
            return receipt;
        } finally {
            if (!committed) {
                removeOwnFiles(cas);
                Files.deleteIfExists(media.toPath());
                Files.deleteIfExists(new File(root, "workflow-skill.json").toPath());
                Files.deleteIfExists(root.toPath());
            }
        }
    }

    static synchronized JSONObject last(Context ctx) throws Exception {
        AtomicFile state = state(ctx, "template-preflight.json");
        if (!state.getBaseFile().isFile()) return null;
        JSONObject result = new JSONObject(new String(state.readFully(), StandardCharsets.UTF_8));
        String job = result.getString("job");
        String profile = result.getString("profile_sha256");
        requireHash(profile);
        String stage = result.getString("stage");
        if (!"agentfactory.android-template-preflight/v1".equals(result.getString("schema"))
                || !BLOCKED.equals(result.getString("status"))
                || !(TEMPLATE_VERIFIED.equals(stage) || AUDIO_VERIFIED.equals(stage) || PLAN_VERIFIED.equals(stage))
                || (TEMPLATE_VERIFIED.equals(stage) && result.has("source_audio"))
                || (PLAN_VERIFIED.equals(stage) != result.has("planning"))) {
            throw new IOException("预检记录无法恢复");
        }
        File folder = jobFolder(ctx, job);
        if (!result.getString("source_sha256").equals(hash(new File(folder, "source.mp4"), SOURCE_LIMIT))
                || !result.getString("skill_sha256").equals(hash(new File(folder, "workflow-skill.json")))
                || !profile.equals(hash(new File(new File(folder, "cas"), profile)))) {
            throw new IOException("已保存的预检证据缺失或被修改");
        }
        if (AUDIO_VERIFIED.equals(stage) || PLAN_VERIFIED.equals(stage)) {
            try {
                verifyAudio(folder, result);
            } catch (IOException | JSONException badAudio) {
                // The separately verified source/Skill survive a bad WAV. No
                // consumer may reuse the audio until this same job rebuilds it.
                interrupted();
                result.remove("source_audio");
                result.remove("planning");
                result.put("stage", TEMPLATE_VERIFIED);
                write(state, result);
            }
        }
        if (PLAN_VERIFIED.equals(result.getString("stage"))) verifyPlan(folder, result, result.getJSONObject("planning"));
        return result;
    }

    static synchronized JSONObject prepareAudio(Context ctx, String job, CommitGate gate) throws Exception {
        interrupted();
        JSONObject result = last(ctx);
        if (result == null || !job.equals(result.getString("job"))) {
            throw new IOException("本机任务已切换，请重新打开对应任务");
        }
        if (AUDIO_VERIFIED.equals(result.getString("stage")) || PLAN_VERIFIED.equals(result.getString("stage"))) return result;

        File folder = jobFolder(ctx, job);
        File media = new File(folder, "source.mp4");
        File wave = new File(folder, AUDIO_FILE);
        boolean committed = false;
        try {
            long samples = OfflineAudio.prepare(ctx, Uri.fromFile(media), wave);
            OfflineAudio.verify(wave, samples);
            String sourceSHA = result.getString("source_sha256");
            if (!sourceSHA.equals(hash(media, SOURCE_LIMIT))) {
                throw new IOException("口播原片在音频准备期间发生变化");
            }
            result.put("source_audio", new JSONObject()
                    .put("source_sha256", sourceSHA)
                    .put("sha256", hash(wave, OfflineAudio.MAX_WAV_BYTES))
                    .put("sample_rate_hz", OfflineAudio.SAMPLE_RATE)
                    .put("channels", 1).put("bits_per_sample", 16).put("samples", samples));
            result.put("stage", AUDIO_VERIFIED);
            gate.commit(state(ctx, "template-preflight.json"), result);
            committed = true;
            return result;
        } finally {
            if (!committed) new AtomicFile(wave).delete();
        }
    }

    static boolean hasTimedSpeech(Context ctx, JSONObject job) {
        if (job == null || !AUDIO_VERIFIED.equals(job.optString("stage"))) return false;
        try {
            return new File(jobFolder(ctx, job.optString("job")), SPEECH_FILE).isFile();
        } catch (IOException invalidJob) {
            return false;
        }
    }

    static synchronized JSONObject preparePlan(Context ctx, String job, CommitGate gate) throws Exception {
        interrupted();
        JSONObject receipt = last(ctx);
        if (receipt == null || !job.equals(receipt.getString("job"))) throw new IOException("本机任务已切换");
        if (PLAN_VERIFIED.equals(receipt.getString("stage"))) return receipt;
        if (!hasTimedSpeech(ctx, receipt)) throw new IOException("缺少同一原片的可核验转录，尚未生成计划");

        Catalog library = restoreRelease(ctx);
        if (library == null || !library.pin.equals(receipt.getString("release_sha256"))) {
            throw new IOException("请选择本任务已绑定的冻结模板发布版本");
        }
        File folder = jobFolder(ctx, job);
        JSONObject audio = receipt.getJSONObject("source_audio");
        JSONObject request = new JSONObject().put("schema", "agentfactory.android-plan-request/v1")
                .put("pcm_sha256", audio.getString("sha256")).put("pcm_samples", audio.getLong("samples"))
                .put("speech_sha256", hash(new File(folder, SPEECH_FILE), SPEECH_LIMIT))
                .put("clock", sourceClock(new File(folder, "source.mp4")));
        for (String key : PLAN_JOB_FIELDS) request.put(key, receipt.getString(key));
        File in = Files.createTempFile(ctx.getCacheDir().toPath(), "af-plan-", ".json").toFile();
        try {
            Files.write(in.toPath(), request.toString().getBytes(StandardCharsets.UTF_8));
            JSONObject plan = run(ctx, "android-editing-plan", "-job", folder.getPath(),
                    "-release-db", library.db.getPath(), "-request", in.getPath());
            verifyPlan(folder, receipt, plan);
            receipt.put("planning", plan).put("stage", PLAN_VERIFIED);
            gate.commit(state(ctx, "template-preflight.json"), receipt);
            return receipt;
        } finally {
            Files.deleteIfExists(in.toPath());
        }
    }

    private static final String[] PLAN_JOB_FIELDS = {
            "job", "source_sha256", "release_sha256", "template", "rule_sha256", "profile_sha256", "skill_sha256"
    };

    private static void verifyPlan(File folder, JSONObject job, JSONObject plan) throws Exception {
        for (String key : PLAN_JOB_FIELDS) {
            if (!job.getString(key).equals(plan.getString(key))) throw new IOException("计划与本机任务证据不一致");
        }
        String planSHA = plan.getString("plan_sha256");
        requireHash(planSHA);
        if (!"agentfactory.android-base-plan/v1".equals(plan.getString("schema"))
                || plan.getLong("frames") < 30 || plan.getInt("caption_count") < 1
                || !plan.getString("pcm_sha256").equals(job.getJSONObject("source_audio").getString("sha256"))
                || !plan.getString("speech_sha256").equals(hash(new File(folder, SPEECH_FILE), SPEECH_LIMIT))
                || !planSHA.equals(hash(new File(new File(folder, "cas"), planSHA)))) {
            throw new IOException("已保存的本机计划证据缺失、无效或被修改");
        }
    }

    private static JSONObject sourceClock(File media) throws Exception {
        MediaExtractor extractor = new MediaExtractor();
        try {
            extractor.setDataSource(media.getPath());
            if (extractor.getTrackCount() != 2) throw new IOException("本机规划需要一条视频轨和一条音轨");
            int vi = -1;
            MediaFormat video = null, audio = null;
            for (int i = 0; i < extractor.getTrackCount(); i++) {
                MediaFormat track = extractor.getTrackFormat(i);
                String mime = track.getString(MediaFormat.KEY_MIME);
                if (mime != null && mime.startsWith("video/")) {
                    video = track;
                    vi = i;
                } else if (mime != null && mime.startsWith("audio/")) {
                    audio = track;
                }
            }
            if (video == null || audio == null || !video.containsKey(MediaFormat.KEY_DURATION)
                    || !audio.containsKey(MediaFormat.KEY_DURATION)) {
                throw new IOException("无法取得原片的音视频时钟");
            }
            extractor.selectTrack(vi);
            JSONArray pts = new JSONArray();
            while (extractor.getSampleTrackIndex() == vi) {
                interrupted();
                if (pts.length() >= 54_000) throw new IOException("本机规划超过可验证的时间轴范围");
                pts.put(extractor.getSampleTime());
                extractor.advance();
            }
            return new JSONObject().put("width", video.getInteger(MediaFormat.KEY_WIDTH))
                    .put("height", video.getInteger(MediaFormat.KEY_HEIGHT))
                    .put("rotation", video.containsKey(MediaFormat.KEY_ROTATION) ? video.getInteger(MediaFormat.KEY_ROTATION) : 0)
                    .put("video_mime", video.getString(MediaFormat.KEY_MIME))
                    .put("audio_mime", audio.getString(MediaFormat.KEY_MIME))
                    .put("video_duration_us", video.getLong(MediaFormat.KEY_DURATION))
                    .put("audio_duration_us", audio.getLong(MediaFormat.KEY_DURATION)).put("video_pts_us", pts);
        } finally {
            extractor.release();
        }
    }

    private static File jobFolder(Context ctx, String job) throws IOException {
        if (!job.matches("job-[0-9]+")) throw new IOException("预检任务标识无效");
        return new File(directory(ctx, "template-preflights"), job);
    }

    private static void verifyAudio(File folder, JSONObject record) throws Exception {
        JSONObject audio = record.getJSONObject("source_audio");
        File wave = new File(folder, AUDIO_FILE);
        if (!record.getString("source_sha256").equals(audio.getString("source_sha256"))
                || audio.getInt("sample_rate_hz") != OfflineAudio.SAMPLE_RATE
                || audio.getInt("channels") != 1 || audio.getInt("bits_per_sample") != 16) {
            throw new IOException("识别音频与原片或格式不匹配");
        }
        OfflineAudio.verify(wave, audio.getLong("samples"));
        if (!audio.getString("sha256").equals(hash(wave, OfflineAudio.MAX_WAV_BYTES))) {
            throw new IOException("识别音频摘要不匹配");
        }
    }

    private static Catalog catalog(Context ctx, File db, String pin) throws Exception {
        JSONObject catalog = run(ctx, "template-rule-inspect", "-template-rule-db", db.getPath(),
                "-template-release-sha256", pin);
        JSONArray entries = catalog.getJSONArray("rules");
        if (!"agentfactory.frozen-template/v1".equals(catalog.getString("schema"))
                || entries.length() < 1 || entries.length() > 8) throw new IOException("模板库没有可验证版本");
        return new Catalog(db, pin, entries);
    }

    private static JSONObject run(Context ctx, String... args) throws Exception {
        File command = new File(ctx.getApplicationInfo().nativeLibraryDir, "libagentfactory.so");
        if (!command.canExecute()) throw new IOException("APK 没有该架构的 AgentFactory 内核");
        File work = Files.createTempDirectory(ctx.getCacheDir().toPath(), "af-template-").toFile();
        File out = new File(work, "stdout.json");
        File err = new File(work, "stderr");
        Process child = null;
        try {
            String[] argv = new String[args.length + 1];
            argv[0] = command.getPath();
            System.arraycopy(args, 0, argv, 1, args.length);
            ProcessBuilder builder = new ProcessBuilder(argv).directory(work).redirectOutput(out).redirectError(err);
            builder.environment().put("TMPDIR", work.getPath());
            builder.environment().remove("AF_FFMPEG_BIN");
            child = builder.start();
            child.getOutputStream().close();
            if (!child.waitFor(65, TimeUnit.SECONDS)) throw new IOException("AgentFactory 模板验证超时");
            if (child.exitValue() != 0) {
                byte[] buf = new byte[2048];
                String detail;
                try (InputStream stream = Files.newInputStream(err.toPath())) {
                    int n = stream.read(buf);
                    detail = n > 0 ? new String(buf, 0, n, StandardCharsets.UTF_8).trim() : "";
                }
                java.util.function.Consumer<String> observer = nativeDiagnostic;
                if (observer != null) observer.accept(detail);
                if (detail.equals("frozen release differs from pinned digest")) {
                    throw new IOException("发布清单 SHA-256 不匹配");
                }
                String phase = "android-editing-plan".equals(args[0]) ? "本机计划" : "冻结模板";
                throw new IOException(phase + "没有通过验证（AgentFactory 退出码 " + child.exitValue() + "）");
            }
            if (out.length() == 0 || out.length() > (1 << 20)) {
                throw new IOException("AgentFactory 没有返回有效大小的模板结果");
            }
            return new JSONObject(new String(Files.readAllBytes(out.toPath()), StandardCharsets.UTF_8));
        } finally {
            if (child != null && child.isAlive()) child.destroyForcibly();
            Files.deleteIfExists(out.toPath());
            Files.deleteIfExists(err.toPath());
            Files.deleteIfExists(work.toPath());
        }
    }

    private static long durationWithAudio(File file) throws IOException {
        MediaExtractor x = new MediaExtractor();
        long duration = 0;
        boolean audio = false;
        try {
            x.setDataSource(file.getPath());
            for (int i = 0; i < x.getTrackCount(); i++) {
                MediaFormat f = x.getTrackFormat(i);
                String m = f.getString(MediaFormat.KEY_MIME);
                if (m == null) continue;
                audio |= m.startsWith("audio/");
                if (m.startsWith("video/") && f.containsKey(MediaFormat.KEY_DURATION)) {
                    duration = Math.max(duration, f.getLong(MediaFormat.KEY_DURATION) / 1000);
                }
            }
        } finally {
            x.release();
        }
        if (!audio || duration <= 0) throw new IOException("口播原片必须包含实际视频和音轨");
        return duration;
    }

    private static String copy(Context ctx, Uri input, File dst, long limit) throws Exception {
        MessageDigest sha = MessageDigest.getInstance("SHA-256");
        try (InputStream in = ctx.getContentResolver().openInputStream(input); FileOutputStream out = new FileOutputStream(dst)) {
            if (in == null) throw new IOException("无法打开所选文件");
            byte[] buf = new byte[65536];
            long total = 0;
            int n;
            while ((n = in.read(buf)) != -1) {
                interrupted();
                total += n;
                if (total > limit) throw new IOException("所选文件超出本机大小限制");
                out.write(buf, 0, n);
                sha.update(buf, 0, n);
            }
            if (total == 0) throw new IOException("所选文件为空");
            out.getFD().sync();
        }
        return hex(sha.digest());
    }

    private static String hash(File file) throws Exception {
        return hash(file, 1 << 20);
    }

    private static String hash(File file, long limit) throws Exception {
        if (!file.isFile() || file.length() == 0 || file.length() > limit) throw new IOException("证据文件不存在或大小异常");
        MessageDigest sha = MessageDigest.getInstance("SHA-256");
        try (InputStream in = Files.newInputStream(file.toPath())) {
            byte[] b = new byte[65536];
            long total = 0;
            int n;
            while ((n = in.read(b)) != -1) {
                interrupted();
                total += n;
                if (total > limit) throw new IOException("证据文件超出大小限制");
                sha.update(b, 0, n);
            }
        }
        return hex(sha.digest());
    }

    private static String hex(byte[] bytes) {
        StringBuilder out = new StringBuilder(bytes.length * 2);
        for (byte b : bytes) out.append(Character.forDigit((b >>> 4) & 15, 16)).append(Character.forDigit(b & 15, 16));
        return out.toString();
    }

    private static void requireHash(String hash) throws IOException {
        if (!hash.matches("[a-f0-9]{64}")) throw new IOException("需填写来自发布方的 64 位 SHA-256");
    }

    private static void interrupted() throws InterruptedException {
        if (Thread.currentThread().isInterrupted()) throw new InterruptedException("已取消");
    }

    private static void removeOwnFiles(File directory) throws IOException {
        File[] files = directory.listFiles();
        if (files == null) return;
        for (File p : files) Files.deleteIfExists(p.toPath());
        Files.deleteIfExists(directory.toPath());
    }

    private static File directory(Context ctx, String name) throws IOException {
        File result = new File(ctx.getFilesDir(), name);
        Files.createDirectories(result.toPath());
        return result;
    }

    private static AtomicFile state(Context ctx, String name) {
        return new AtomicFile(new File(ctx.getFilesDir(), name));
    }

    private static void write(AtomicFile file, JSONObject value) throws IOException, org.json.JSONException {
        byte[] data = value.toString(2).getBytes(StandardCharsets.UTF_8);
        FileOutputStream out = file.startWrite();
        try {
            out.write(data);
            file.finishWrite(out);
        } catch (IOException e) {
            file.failWrite(out);
            throw e;
        }
        // AtomicFile may log a sync/rename failure instead of throwing it.
        if (!Arrays.equals(data, file.readFully())) throw new IOException("无法确认本机任务已保存");
    }
}
