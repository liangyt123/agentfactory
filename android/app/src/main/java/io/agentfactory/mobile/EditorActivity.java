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
    private final ExecutorService worker = Executors.newSingleThreadExecutor();
    private LinearLayout controls;
    private FrameLayout screen;
    private TextView status;
    private Button pick, export, reopen;
    private VideoView player;
    private Uri input, lastExport;
    private boolean exporting;

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        controls = new LinearLayout(this);
        controls.setOrientation(LinearLayout.VERTICAL);
        pick = button(R.id.import_video, "导入视频", () -> {
            Intent open = new Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("video/*");
            open.putExtra(DocumentsContract.EXTRA_INITIAL_URI, DocumentsContract.buildRootUri("com.android.providers.downloads.documents", "downloads"));
            startActivityForResult(open, PICK_VIDEO);
        });
        export = button(R.id.export_video, "导出到系统相册", this::export);
        reopen = button(R.id.reopen_video, "重新打开导出文件", () -> preview(lastExport, true));
        status = new TextView(this);
        status.setId(R.id.preview_status);
        controls.addView(status);
        screen = new FrameLayout(this);
        controls.addView(screen, new LinearLayout.LayoutParams(-1, 0, 1f));
        setContentView(controls);
        String saved = getPreferences(MODE_PRIVATE).getString("last_export", null);
        if (saved != null) lastExport = Uri.parse(saved);
        export.setEnabled(false);
        reopen.setEnabled(lastExport != null);
        status.setText("等待选择视频");
    }

    private Button button(int id, String label, Runnable action) {
        Button b = new Button(this);
        b.setId(id);
        b.setText(label);
        b.setOnClickListener(v -> action.run());
        controls.addView(b);
        return b;
    }

    @Override protected void onActivityResult(int request, int result, Intent data) {
        super.onActivityResult(request, result, data);
        if (request == PICK_VIDEO && result == RESULT_OK && data != null && data.getData() != null) {
            input = data.getData();
            preview(input, false);
        }
    }

    private void preview(Uri uri, boolean exported) {
        if (uri == null) return;
        if (player != null) player.stopPlayback();
        screen.removeAllViews();
        export.setEnabled(false);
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
                status.setText(exported ? "导出视频已出画" : "导入视频已出画");
                export.setEnabled(input != null && !exporting);
            }
            return false;
        });
        current.setOnErrorListener((mp, what, extra) -> {
            if (current == player) {
                status.setText("视频解码失败：" + what + "/" + extra);
                export.setEnabled(false);
            }
            return true;
        });
        current.setVideoURI(uri);
    }

    private void export() {
        if (input == null || exporting) return;
        exporting = true;
        pick.setEnabled(false);
        export.setEnabled(false);
        reopen.setEnabled(false);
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
        pick.setEnabled(true);
        export.setEnabled(input != null);
        if (saved != null) lastExport = saved;
        reopen.setEnabled(lastExport != null);
        status.setText(error == null ? "已导出到 Movies/AgentFactory" : "导出失败：" + error.getMessage());
    }

    @Override protected void onDestroy() {
        if (player != null) player.stopPlayback();
        worker.shutdown();
        super.onDestroy();
    }
}
