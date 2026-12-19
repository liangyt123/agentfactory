package io.agentfactory.mobile;

import android.app.Activity;
import android.content.Intent;
import android.media.MediaPlayer;
import android.net.Uri;
import android.os.Bundle;
import android.provider.DocumentsContract;
import android.view.ViewGroup;
import android.widget.Button;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.TextView;
import android.widget.VideoView;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

public final class EditorActivity extends Activity {
    private static final int PICK_VIDEO = 1;
    private static final int PICK_SRT = 2;
    private static final int PICK_TRANSCRIPT = 3;
    private final ExecutorService worker = Executors.newSingleThreadExecutor();
    private LinearLayout controls;
    private FrameLayout screen;
    private TextView status;
    private Button pick, export, reopen, subtitles, transcriptPicker, audio, templates;
    private Uri pendingSrt;
    private VideoView player;
    private Uri input, lastExport;
    private boolean exporting, ingesting, preparing, previewReady, subtitleOwnsStatus;

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        controls = new LinearLayout(this);
        controls.setOrientation(LinearLayout.VERTICAL);
        pick = button(R.id.import_video, "导入视频", () -> {
            Intent open = new Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("video/*");
            open.putExtra(DocumentsContract.EXTRA_INITIAL_URI, DocumentsContract.buildRootUri("com.android.providers.downloads.documents", "downloads"));
            startActivityForResult(open, PICK_VIDEO);
        });
        templates = button(R.id.open_template_job, "按模板制作", () ->
                startActivity(new Intent(this, TemplateActivity.class).setData(input)));
        audio = button(R.id.prepare_audio, "提取离线识别音频", this::prepareAudio);
        export = button(R.id.export_video, "导出到系统相册", this::export);
        reopen = button(R.id.reopen_video, "重新打开导出文件", () -> preview(lastExport, true));
        subtitles = button(R.id.import_subtitles, "选择 SRT 字幕", () -> chooseSubtitle(PICK_SRT));
        transcriptPicker = button(R.id.import_transcript, "选择转录 JSON 并校验", () -> chooseSubtitle(PICK_TRANSCRIPT));
        if (state != null && state.getString("pending_srt") != null) {
            pendingSrt = Uri.parse(state.getString("pending_srt"));
        }
        transcriptPicker.setEnabled(pendingSrt != null);
        status = new TextView(this);
        status.setId(R.id.preview_status);
        controls.addView(status);
        screen = new FrameLayout(this);
        controls.addView(screen, new LinearLayout.LayoutParams(-1, 0, 1f));
        setContentView(controls);
        String saved = getPreferences(MODE_PRIVATE).getString("last_export", null);
        if (saved != null) lastExport = Uri.parse(saved);
        String savedInput = getPreferences(MODE_PRIVATE).getString("input_video", null);
        if (savedInput != null) input = Uri.parse(savedInput);
        updateControls();
        status.setText(pendingSrt == null ? "等待选择视频" : "SRT 已选，请选择配套转录 JSON");
        if (input != null) preview(input, false);
    }

    private Button button(int id, String label, Runnable action) {
        Button b = new Button(this);
        b.setId(id);
        b.setText(label);
        b.setOnClickListener(v -> action.run());
        controls.addView(b);
        return b;
    }

    private void chooseSubtitle(int request) {
        subtitleOwnsStatus = true;
        Intent open = new Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*");
        open.putExtra(DocumentsContract.EXTRA_INITIAL_URI,
                DocumentsContract.buildDocumentUri("com.android.externalstorage.documents", "primary:Download"));
        status.setText(request == PICK_SRT ? "请选择 SRT 字幕" : "请选择配套转录 JSON");
        startActivityForResult(open, request);
    }

    @Override protected void onSaveInstanceState(Bundle out) {
        super.onSaveInstanceState(out);
        if (pendingSrt != null) out.putString("pending_srt", pendingSrt.toString());
    }

    @Override protected void onActivityResult(int request, int result, Intent data) {
        super.onActivityResult(request, result, data);
        if (request == PICK_VIDEO && result == RESULT_OK && data != null && data.getData() != null) {
            Uri selected = data.getData();
            try {
                getContentResolver().takePersistableUriPermission(selected, Intent.FLAG_GRANT_READ_URI_PERMISSION);
            } catch (SecurityException e) {
                status.setText("无法保留视频读取权限，请重新选择文件");
                return;
            }
            Uri previous = input;
            input = selected;
            getPreferences(MODE_PRIVATE).edit().putString("input_video", selected.toString()).apply();
            if (previous != null && !previous.equals(selected)) {
                try {
                    getContentResolver().releasePersistableUriPermission(previous, Intent.FLAG_GRANT_READ_URI_PERMISSION);
                } catch (SecurityException ignored) {
                    // A prior document may already have been revoked by its provider.
                }
            }
            preview(input, false);
        } else if (request == PICK_SRT || request == PICK_TRANSCRIPT) {
            Uri selected = result == RESULT_OK && data != null ? data.getData() : null;
            if (selected == null) {
                status.setText("已取消选择文件");
            } else if (request == PICK_SRT) {
                pendingSrt = selected;
                transcriptPicker.setEnabled(true);
                status.setText("SRT 已选，请选择配套转录 JSON");
            } else if (pendingSrt != null) {
                Uri srt = pendingSrt;
                pendingSrt = null;
                ingestSubtitles(srt, selected);
            }
        }
    }

    private boolean busy() {
        return exporting || ingesting || preparing;
    }

    private void updateControls() {
        boolean idle = !busy();
        pick.setEnabled(idle);
        subtitles.setEnabled(idle);
        transcriptPicker.setEnabled(idle && pendingSrt != null);
        export.setEnabled(idle && input != null && previewReady);
        audio.setEnabled(idle && input != null && previewReady);
        templates.setEnabled(idle && input != null && previewReady);
        reopen.setEnabled(idle && lastExport != null);
    }

    private void prepareAudio() {
        if (input == null || busy() || !previewReady) return;
        preparing = true;
        Uri source = input;
        updateControls();
        status.setText("正在离线解码音频");
        worker.execute(() -> {
            String message;
            try {
                OfflineAudio.prepare(getApplicationContext(), source,
                        new java.io.File(getFilesDir(), "asr-input.wav"));
                message = "离线识别音频已就绪";
            } catch (Exception e) {
                message = "音频提取失败：" + e.getMessage();
            }
            String result = message;
            runOnUiThread(() -> {
                if (isDestroyed()) return;
                preparing = false;
                updateControls();
                status.setText(result);
            });
        });
    }

    private void ingestSubtitles(Uri srt, Uri transcript) {
        ingesting = true;
        updateControls();
        status.setText("正在离线校验字幕");
        worker.execute(() -> {
            String message;
            try {
                int count = SubtitleInventory.run(getApplicationContext(), srt, transcript);
                message = "字幕校验通过：" + count + " 条";
            } catch (Exception e) {
                message = "字幕校验失败：" + e.getMessage();
            }
            String result = message;
            runOnUiThread(() -> {
                if (isDestroyed()) return;
                ingesting = false;
                updateControls();
                status.setText(result);
            });
        });
    }

    private void preview(Uri uri, boolean exported) {
        if (uri == null) return;
        subtitleOwnsStatus = false;
        VideoView previous = player;
        player = null;
        if (previous != null) previous.stopPlayback();
        screen.removeAllViews();
        previewReady = false;
        updateControls();
        status.setText("正在解码");
        VideoView current = new VideoView(this);
        player = current;
        screen.addView(current, new FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT, android.view.Gravity.CENTER));
        current.setOnPreparedListener(mp -> {
            mp.setLooping(true);
            current.start();
        });
        current.setOnInfoListener((mp, what, extra) -> {
            if (current == player && what == MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START) {
                previewReady = true;
                if (!busy() && !subtitleOwnsStatus) status.setText(exported ? "导出视频已出画" : "导入视频已出画");
                updateControls();
            }
            return false;
        });
        current.setOnErrorListener((mp, what, extra) -> {
            if (current == player) {
                previewReady = false;
                if (!busy() && !subtitleOwnsStatus) status.setText("视频解码失败：" + what + "/" + extra);
                updateControls();
            }
            return true;
        });
        current.setVideoURI(uri);
    }

    private void export() {
        if (input == null || busy() || !previewReady) return;
        exporting = true;
        updateControls();
        status.setText("正在导出");
        Uri source = input;
        worker.execute(() -> {
            try {
                Uri saved = Mp4Export.save(getApplicationContext(), source);
                getPreferences(MODE_PRIVATE).edit().putString("last_export", saved.toString()).commit();
                runOnUiThread(() -> finishExport(saved, null));
            } catch (Exception e) {
                runOnUiThread(() -> finishExport(null, e));
            }
        });
    }

    private void finishExport(Uri saved, Exception error) {
        if (isDestroyed()) return;
        exporting = false;
        if (saved != null) lastExport = saved;
        updateControls();
        status.setText(error == null ? "已导出到 Movies/AgentFactory" : "导出失败：" + error.getMessage());
    }

    @Override protected void onDestroy() {
        if (player != null) player.stopPlayback();
        worker.shutdown();
        super.onDestroy();
    }
}
