package io.agentfactory.mobile;

import android.content.Context;
import android.graphics.Bitmap;
import android.graphics.Canvas;
import android.graphics.Color;
import android.graphics.Matrix;
import android.graphics.Paint;
import android.graphics.PorterDuff;
import android.graphics.RectF;
import android.graphics.Typeface;
import android.media.MediaExtractor;
import android.media.MediaFormat;
import android.net.Uri;
import android.os.Handler;
import android.os.Looper;

import androidx.media3.common.Effect;
import androidx.media3.common.MediaItem;
import androidx.media3.common.MimeTypes;
import androidx.media3.common.util.UnstableApi;
import androidx.media3.common.util.Clock;
import androidx.media3.effect.BitmapOverlay;
import androidx.media3.effect.MatrixTransformation;
import androidx.media3.effect.OverlayEffect;
import androidx.media3.transformer.Composition;
import androidx.media3.transformer.EditedMediaItem;
import androidx.media3.transformer.Effects;
import androidx.media3.transformer.ExportException;
import androidx.media3.transformer.ExoPlayerAssetLoader;
import androidx.media3.transformer.ExportResult;
import androidx.media3.transformer.Transformer;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.File;
import java.io.IOException;
import java.io.InputStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.security.MessageDigest;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.List;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicReference;

/** Android backend for the bounded, already verified Go comparison raster. */
@UnstableApi
final class ComparisonRenderer {
    private static final int WIDTH = 720, HEIGHT = 1280, FPS = 30;
    private static final int CAPTION_BACKGROUND = 0xff101722;
    private static final long MAX_SOURCE_BYTES = 128L << 20;

    private ComparisonRenderer() {}

    static ExportResult export(Context context, File source, byte[] raw, String approvedRasterSHA, File output)
            throws Exception {
        if (Looper.myLooper() == Looper.getMainLooper()) throw new IOException("Render must be awaited off the UI thread");
        if (output.exists() || raw.length == 0 || raw.length > 256 * 1024 || !sha(raw).equals(approvedRasterSHA)) {
            throw new IOException("Comparison raster is absent, unapproved, or destination already exists");
        }
        Plan plan = new Plan(new JSONObject(new String(raw, StandardCharsets.UTF_8)));
        checkSource(source, plan);
        File staged = Files.createTempFile(output.getParentFile().toPath(), "comparison-", ".mp4").toFile();
        try {
            ExportResult result = encode(context, source, staged, plan);
            if (result.videoFrameCount != plan.frames || !MimeTypes.VIDEO_H264.equals(result.videoMimeType)
                    || !MimeTypes.AUDIO_AAC.equals(result.audioMimeType)
                    || result.audioConversionProcess != ExportResult.CONVERSION_PROCESS_TRANSMUXED
                    || result.videoEncoderName == null || staged.length() < 1) {
                throw new IOException("Comparison codec contract: frames=" + result.videoFrameCount + "/" + plan.frames
                        + ", dimensions=" + result.width + "x" + result.height + ", video=" + result.videoMimeType
                        + ", encoder=" + result.videoEncoderName + ", audio=" + result.audioMimeType
                        + ", audio conversion=" + result.audioConversionProcess + ", empty=" + (staged.length() < 1));
            }
            outputRotation(staged, result);
            if (!sourceSHA(source).equals(plan.sourceSHA)) throw new IOException("Comparison source changed during encoding");
            Files.move(staged.toPath(), output.toPath());
            return result;
        } finally {
            Files.deleteIfExists(staged.toPath());
        }
    }

    private static ExportResult encode(Context context, File source, File staged, Plan plan) throws Exception {
        CountDownLatch done = new CountDownLatch(1);
        AtomicReference<Transformer> active = new AtomicReference<>();
        AtomicReference<ExportResult> result = new AtomicReference<>();
        AtomicReference<Exception> failure = new AtomicReference<>();
        Handler main = new Handler(Looper.getMainLooper());
        main.post(() -> {
            try {
                Transformer encoder = new Transformer.Builder(context.getApplicationContext())
                        .setVideoMimeType(MimeTypes.VIDEO_H264)
                        // Keep the documented landscape-codec / portrait-display path for older AVC encoders.
                        // Backpressure the codec; preserve actual frames instead of skipping or padding them.
                        .experimentalSetMaxFramesInEncoder(1)
                        // Encoder backpressure alone cannot prevent a startup SurfaceTexture
                        // queue from dropping frames before they ever reach the encoder.
                        .setAssetLoaderFactory(new ExoPlayerAssetLoader.Factory(
                                context.getApplicationContext(),
                                new SerialVideoDecoderFactory(context), Clock.DEFAULT))
                        .addListener(new Transformer.Listener() {
                            @Override public void onCompleted(Composition composition, ExportResult report) {
                                result.set(report);
                                done.countDown();
                            }

                            @Override public void onError(Composition composition, ExportResult report, ExportException e) {
                                failure.set(e);
                                done.countDown();
                            }
                        }).build();
                active.set(encoder);
                List<Effect> effects = Arrays.asList((MatrixTransformation) plan::presenterTransform,
                        new OverlayEffect(Collections.singletonList(new PaintFrames(plan))));
                EditedMediaItem clip = new EditedMediaItem.Builder(MediaItem.fromUri(Uri.fromFile(source)))
                        .setEffects(new Effects(Collections.emptyList(), effects)).build();
                encoder.start(clip, staged.getPath());
            } catch (RuntimeException e) {
                failure.set(e);
                done.countDown();
            }
        });
        try {
            if (!done.await(120, TimeUnit.SECONDS)) throw new IOException("Comparison codec timed out");
        } catch (InterruptedException | IOException e) {
            CountDownLatch stopped = new CountDownLatch(1);
            main.post(() -> {
                try {
                    Transformer encoder = active.get();
                    if (encoder != null) encoder.cancel();
                } finally {
                    stopped.countDown();
                }
            });
            try {
                stopped.await(10, TimeUnit.SECONDS);
            } catch (InterruptedException ignored) {
                Thread.currentThread().interrupt();
            }
            throw e;
        }
        if (failure.get() != null) throw failure.get();
        if (result.get() == null) throw new IOException("Android encoder returned no comparison output");
        return result.get();
    }

    static int outputRotation(File output, ExportResult result) throws IOException {
        MediaExtractor extractor = new MediaExtractor();
        try {
            extractor.setDataSource(output.getPath());
            if (extractor.getTrackCount() != 2) throw new IOException("Comparison output track count changed");
            for (int i = 0; i < extractor.getTrackCount(); i++) {
                MediaFormat info = extractor.getTrackFormat(i);
                if (!MimeTypes.VIDEO_H264.equals(info.getString(MediaFormat.KEY_MIME))) continue;
                int width = info.getInteger(MediaFormat.KEY_WIDTH);
                int height = info.getInteger(MediaFormat.KEY_HEIGHT);
                int rotation = info.containsKey(MediaFormat.KEY_ROTATION)
                        ? info.getInteger(MediaFormat.KEY_ROTATION) : 0;
                boolean portrait = width == WIDTH && height == HEIGHT && rotation == 0;
                boolean rotated = width == HEIGHT && height == WIDTH && (rotation == 90 || rotation == 270);
                if (width != result.width || height != result.height || (!portrait && !rotated)) {
                    throw new IOException("Comparison portrait presentation lost: coded=" + width + "x" + height
                            + ", rotation=" + rotation + ", codec=" + result.width + "x" + result.height);
                }
                return rotation;
            }
            throw new IOException("Comparison output lacks its AVC track");
        } finally {
            extractor.release();
        }
    }

    private static void checkSource(File source, Plan plan) throws Exception {
        if (!sourceSHA(source).equals(plan.sourceSHA)) throw new IOException("Comparison source checksum mismatch");
        MediaExtractor extractor = new MediaExtractor();
        try {
            extractor.setDataSource(source.getPath());
            if (extractor.getTrackCount() != 2) throw new IOException("Comparison source requires one video and one audio track");
            int video = -1, audio = -1;
            for (int i = 0; i < extractor.getTrackCount(); i++) {
                MediaFormat info = extractor.getTrackFormat(i);
                String mime = info.getString(MediaFormat.KEY_MIME);
                if (MimeTypes.VIDEO_H264.equals(mime) && info.getInteger(MediaFormat.KEY_WIDTH) == WIDTH
                        && info.getInteger(MediaFormat.KEY_HEIGHT) == HEIGHT
                        && (!info.containsKey(MediaFormat.KEY_ROTATION) || info.getInteger(MediaFormat.KEY_ROTATION) == 0)) video = i;
                if (MimeTypes.AUDIO_AAC.equals(mime)) audio = i;
            }
            if (video < 0 || audio < 0) throw new IOException("Comparison source is not normalized portrait H.264/AAC");
            extractor.selectTrack(video);
            int frame = 0;
            while (extractor.getSampleTrackIndex() == video) {
                if (frame >= plan.frames || Math.abs(extractor.getSampleTime() - frame * 1_000_000L / FPS) > 2) {
                    throw new IOException("Comparison source is not on the approved 30fps clock");
                }
                frame++;
                extractor.advance();
            }
            if (frame != plan.frames) throw new IOException("Comparison source lost approved frames");
        } finally {
            extractor.release();
        }
    }

    private static final class PaintFrames extends BitmapOverlay {
        private final Plan plan;
        private final Bitmap bitmap = Bitmap.createBitmap(WIDTH, HEIGHT, Bitmap.Config.ARGB_8888);
        private final Canvas canvas = new Canvas(bitmap);
        private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);

        PaintFrames(Plan plan) {
            this.plan = plan;
            paint.setTypeface(Typeface.create("sans-serif", Typeface.BOLD));
            paint.setTextAlign(Paint.Align.CENTER);
        }

        @Override public Bitmap getBitmap(long timeUs) {
            int frame = plan.frame(timeUs);
            Scene scene = plan.scene(frame);
            canvas.drawColor(Color.TRANSPARENT, PorterDuff.Mode.CLEAR);
            int clip = canvas.save();
            canvas.clipOutRect(scene.presenter);
            canvas.drawColor(scene.background);
            canvas.restoreToCount(clip);
            for (Ink ink : scene.inks) {
                if (frame < ink.start || frame >= ink.end) continue;
                if (ink.rectangles != null) {
                    subject(ink);
                } else {
                    int i = frame - ink.start;
                    Pose p = i < ink.entry.length ? ink.entry[i] : Pose.REST;
                    text(ink.text, ink.box.centerX() + p.dx, ink.box.top + p.dy, 36, ink.color, p.alpha, false);
                }
            }
            for (Caption c : plan.captions) {
                if (frame < c.start || frame >= c.end) continue;
                paint.setColor(CAPTION_BACKGROUND);
                canvas.drawRect(plan.captionBox, paint);
                text(c.text, plan.captionBox.centerX(), plan.captionBox.centerY(), 34, Color.WHITE, 1, true);
                break;
            }
            return bitmap;
        }

        private void subject(Ink ink) {
            int clip = canvas.save();
            canvas.clipRect(ink.box);
            float scale = Math.min(ink.box.width(), ink.box.height()) / 1000f;
            canvas.translate(ink.box.centerX() - 500f * scale, ink.box.centerY() - 500f * scale);
            canvas.scale(scale, scale);
            for (GraphicRect r : ink.rectangles) {
                paint.setColor(r.color);
                canvas.drawRoundRect(r.bounds, 18, 18, paint);
            }
            canvas.restoreToCount(clip);
        }

        private void text(String value, float x, float y, int size, int color, float alpha, boolean centerY) {
            paint.setColor(color);
            paint.setAlpha(Math.round(255 * alpha));
            paint.setTextSize(size);
            float baseline = centerY ? y - (paint.ascent() + paint.descent()) / 2f : y - paint.ascent();
            canvas.drawText(value, x, baseline, paint);
        }
    }

    private static final class Plan {
        final String sourceSHA;
        final int frames;
        final RectF captionBox;
        final List<Caption> captions = new ArrayList<>();
        final List<Scene> scenes = new ArrayList<>();

        Plan(JSONObject p) throws Exception {
            keys(p, "schema", "source_sha256", "frames", "fps", "width", "height", "caption_box", "captions", "scenes");
            if (!"agentfactory.comparison-raster/v1".equals(p.getString("schema"))
                    || p.getInt("fps") != FPS || p.getInt("width") != WIDTH || p.getInt("height") != HEIGHT) {
                throw new IOException("Unsupported native comparison raster");
            }
            sourceSHA = p.getString("source_sha256");
            frames = p.getInt("frames");
            if (!sourceSHA.matches("[a-f0-9]{64}") || frames < FPS || frames > 900) throw new IOException("Invalid comparison identity");
            captionBox = box(p.getJSONObject("caption_box"), WIDTH, HEIGHT);
            if (captionBox.top < 1000) throw new IOException("Comparison captions outside safe lane");
            JSONArray sceneData = p.getJSONArray("scenes");
            int previous = 0;
            for (int i = 0; i < sceneData.length(); i++) {
                Scene s = new Scene(sceneData.getJSONObject(i), frames);
                if (s.start != previous) {
                    throw new IOException("Malformed comparison scene coverage");
                }
                previous = s.end;
                scenes.add(s);
            }
            if (previous != frames || scenes.size() < 3) throw new IOException("Incomplete native comparison scenes");
            JSONArray cueData = p.getJSONArray("captions");
            previous = 0;
            for (int i = 0; i < cueData.length(); i++) {
                JSONObject c = cueData.getJSONObject(i);
                keys(c, "start_frame", "end_frame", "text");
                Caption item = new Caption(c.getInt("start_frame"), c.getInt("end_frame"), c.getString("text"));
                if (item.start < previous || item.end <= item.start || item.end > frames) {
                    throw new IOException("Invalid comparison caption timing");
                }
                checkText(item.text, 34, captionBox.width());
                captions.add(item);
                previous = item.end;
            }
            if (captions.isEmpty()) throw new IOException("No comparison subtitles");
        }

        int frame(long timeUs) {
            return (int) Math.min(frames - 1, Math.max(0, (timeUs * FPS + 500_000) / 1_000_000));
        }

        Scene scene(int frame) {
            for (Scene s : scenes) if (frame < s.end) return s;
            throw new IllegalStateException("Missing compiled scene");
        }

        Matrix presenterTransform(long timeUs) {
            RectF r = scene(frame(timeUs)).presenter;
            // One continuous decoded source, CSS cover equivalent: scale
            // uniformly, then the overlay clips pixels outside Go's box.
            float scale = Math.max(r.width() / WIDTH, r.height() / HEIGHT);
            Matrix m = new Matrix();
            m.setScale(scale, scale);
            m.postTranslate(2 * r.centerX() / WIDTH - 1, 1 - 2 * r.centerY() / HEIGHT);
            return m;
        }
    }

    private static final class Scene {
        final int start, end, background;
        final RectF presenter;
        final List<Ink> inks = new ArrayList<>();

        Scene(JSONObject s, int frames) throws Exception {
            keys(s, "start_frame", "end_frame", "background", "presenter", "layers");
            start = s.getInt("start_frame");
            end = s.getInt("end_frame");
            if (start < 0 || end <= start || end > frames) throw new IOException("Invalid native scene bounds");
            presenter = box(s.getJSONObject("presenter"), WIDTH, HEIGHT);
            background = color(s.getString("background"));
            JSONArray a = s.getJSONArray("layers");
            if (a.length() > 2) throw new IOException("Unsupported native layer count");
            for (int i = 0; i < a.length(); i++) inks.add(new Ink(a.getJSONObject(i), start, end));
        }
    }

    private static final class Ink {
        final int start, end, color;
        final RectF box;
        final String text;
        final List<GraphicRect> rectangles;
        final Pose[] entry;

        Ink(JSONObject i, int sceneStart, int sceneEnd) throws Exception {
            keys(i, "kind", "start_frame", "end_frame", "box", "color", "text", "graphic", "entry");
            start = i.getInt("start_frame");
            end = i.getInt("end_frame");
            if (start < sceneStart || end <= start || end > sceneEnd) throw new IOException("Invalid native layer timing");
            box = box(i.getJSONObject("box"), WIDTH, 1000);
            color = color(i.getString("color"));
            text = i.getString("text");
            JSONArray poses = i.getJSONArray("entry"), graphic = i.getJSONArray("graphic");
            String kind = i.getString("kind");
            if (poses.length() > 30 || poses.length() > end - start) throw new IOException("Invalid compiled layer entry");
            entry = new Pose[poses.length()];
            for (int n = 0; n < entry.length; n++) {
                JSONObject p = poses.getJSONObject(n);
                keys(p, "dx", "dy", "alpha");
                float dx = (float) p.getDouble("dx"), dy = (float) p.getDouble("dy"), a = (float) p.getDouble("alpha");
                if (!Float.isFinite(dx) || !Float.isFinite(dy) || Math.abs(dx) > WIDTH || Math.abs(dy) > HEIGHT || !(a >= 0 && a <= 1)) {
                    throw new IOException("Invalid compiled pose");
                }
                entry[n] = new Pose(dx, dy, a);
            }
            if ("text".equals(kind) && graphic.length() == 0) {
                checkText(text, 36, box.width());
                rectangles = null;
            } else if ("infographic".equals(kind) && text.isEmpty() && poses.length() == 0
                    && graphic.length() > 0 && graphic.length() <= 24) {
                rectangles = new ArrayList<>();
                for (int n = 0; n < graphic.length(); n++) {
                    JSONObject rect = graphic.getJSONObject(n);
                    keys(rect, "kind", "x", "y", "width", "height", "color");
                    if (!"rect".equals(rect.getString("kind"))) throw new IOException("Unsupported native graphic");
                    rectangles.add(new GraphicRect(box(rect, 1000, 1000), color(rect.getString("color"))));
                }
            } else {
                throw new IOException("Unsupported comparison raster layer: " + kind);
            }
        }
    }

    private static final class GraphicRect {
        final RectF bounds;
        final int color;

        GraphicRect(RectF bounds, int color) {
            this.bounds = bounds;
            this.color = color;
        }
    }

    private static final class Pose {
        static final Pose REST = new Pose(0, 0, 1);
        final float dx, dy, alpha;

        Pose(float dx, float dy, float alpha) {
            this.dx = dx;
            this.dy = dy;
            this.alpha = alpha;
        }
    }

    private static final class Caption {
        final int start, end;
        final String text;

        Caption(int start, int end, String text) {
            this.start = start;
            this.end = end;
            this.text = text;
        }
    }

    private static RectF box(JSONObject o, int maxX, int maxY) throws Exception {
        int x = o.getInt("x"), y = o.getInt("y"), w = o.getInt("width"), h = o.getInt("height");
        if (x < 0 || y < 0 || w <= 0 || h <= 0 || x > maxX - w || y > maxY - h) {
            throw new IOException("Invalid native rectangle");
        }
        return new RectF(x, y, x + w, y + h);
    }

    private static void keys(JSONObject o, String... expected) throws Exception {
        if (o.length() != expected.length) throw new IOException("Unexpected comparison raster fields");
        for (String key : expected) {
            if (!o.has(key)) throw new IOException("Unexpected comparison raster fields");
        }
    }

    private static int color(String raw) throws IOException {
        if (!raw.matches("#[0-9a-fA-F]{6}")) throw new IOException("Unsupported native color");
        return Color.parseColor(raw);
    }

    private static void checkText(String text, int size, float width) throws IOException {
        Paint p = new Paint(Paint.ANTI_ALIAS_FLAG);
        p.setTextSize(size);
        p.setTypeface(Typeface.create("sans-serif", Typeface.BOLD));
        if (text.isEmpty() || text.contains("\n") || text.contains("\r") || p.measureText(text) > width - 8) {
            throw new IOException("Comparison text does not fit the bounded rendering profile");
        }
    }

    static String sha(byte[] bytes) throws Exception {
        return hex(MessageDigest.getInstance("SHA-256").digest(bytes));
    }

    static String sourceSHA(File file) throws Exception {
        long n = 0;
        if (!file.isFile() || file.length() < 1 || file.length() > MAX_SOURCE_BYTES) {
            throw new IOException("Invalid native comparison source length");
        }
        MessageDigest d = MessageDigest.getInstance("SHA-256");
        try (InputStream in = Files.newInputStream(file.toPath())) {
            byte[] buf = new byte[65536];
            for (int c; (c = in.read(buf)) >= 0;) {
                if ((n += c) > MAX_SOURCE_BYTES) throw new IOException("Comparison source grew past its limit");
                d.update(buf, 0, c);
            }
        }
        if (n < 1) throw new IOException("Empty comparison source");
        return hex(d.digest());
    }

    private static String hex(byte[] bytes) {
        StringBuilder s = new StringBuilder(bytes.length * 2);
        for (byte b : bytes) s.append(Character.forDigit((b >>> 4) & 15, 16)).append(Character.forDigit(b & 15, 16));
        return s.toString();
    }
}
