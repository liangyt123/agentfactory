package io.agentfactory.mobile;

import android.app.Activity;
import android.content.Intent;
import android.net.Uri;
import android.os.Bundle;
import android.provider.DocumentsContract;
import android.view.View;
import android.widget.ArrayAdapter;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.Spinner;
import android.widget.TextView;

import org.json.JSONObject;

import java.util.ArrayList;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;

public final class TemplateActivity extends Activity {
    private static final int PICK_RELEASE = 1;

    private final ExecutorService worker = Executors.newSingleThreadExecutor();
    private EditText pinField;
    private Spinner versions;
    private Button importRelease, prepare, resume, cancel;
    private TextView status;
    private Uri source;
    private Future<?> current;
    private TemplatePreparation.CommitGate currentGate;
    private boolean stopAfterCommit;
    private int generation;
    private TemplatePreparation.Catalog library;
    private JSONObject checkpoint;

    @Override public void onCreate(Bundle saved) {
        super.onCreate(saved);
        source = getIntent().getData();
        LinearLayout layout = new LinearLayout(this);
        layout.setOrientation(LinearLayout.VERTICAL);
        int padding = Math.round(16 * getResources().getDisplayMetrics().density);
        layout.setPadding(padding, padding, padding, padding);
        TextView heading = new TextView(this);
        heading.setText("模板制作 · 离线准备");
        heading.setTextSize(22);
        layout.addView(heading);
        TextView explain = new TextView(this);
        explain.setText("从发布方取得冻结模板库和独立的发布清单 SHA-256。导入后可选择明确版本。原片来自上一页，不会上传。");
        layout.addView(explain);
        pinField = new EditText(this);
        pinField.setId(R.id.template_pin);
        pinField.setHint("发布清单 SHA-256");
        pinField.setSingleLine();
        layout.addView(pinField);
        importRelease = button(layout, R.id.import_template_release, "导入冻结模板库", this::chooseRelease);
        versions = new Spinner(this);
        versions.setId(R.id.template_versions);
        layout.addView(versions);
        prepare = button(layout, R.id.prepare_template_job, "开始模板与音频准备", this::prepare);
        resume = button(layout, R.id.resume_template_audio, "继续上次任务的音频准备", this::resumeJob);
        cancel = button(layout, R.id.cancel_template_job, "取消当前准备", this::cancel);
        status = new TextView(this);
        status.setId(R.id.template_status);
        layout.addView(status);
        setContentView(layout);
        begin("正在读取本机模板任务", gate -> {
            TemplatePreparation.Catalog restored = TemplatePreparation.restoreRelease(getApplicationContext());
            JSONObject last = null;
            String failure = null;
            try {
                last = TemplatePreparation.last(getApplicationContext());
            } catch (InterruptedException cancelled) {
                throw cancelled;
            } catch (Exception e) {
                failure = e.getMessage();
            }
            JSONObject restoredReceipt = last;
            String error = failure;
            return () -> {
                if (restored != null) installCatalog(restored);
                checkpoint = restoredReceipt;
                if (error != null) status.setText("预检未通过：" + error);
                else status.setText(restoredReceipt == null ? (restored == null ? "请选择冻结模板库" : "请选择模板版本")
                        : "上次任务：" + status(restoredReceipt));
            };
        });
    }

    private Button button(LinearLayout layout, int id, String label, Runnable action) {
        Button b = new Button(this);
        b.setId(id);
        b.setText(label);
        b.setOnClickListener(v -> action.run());
        layout.addView(b);
        return b;
    }

    private void chooseRelease() {
        if (!pinField.getText().toString().trim().matches("[a-f0-9]{64}")) {
            status.setText("请填写发布方单独提供的 SHA-256");
            return;
        }
        Intent pick = new Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*");
        pick.putExtra(DocumentsContract.EXTRA_INITIAL_URI,
                DocumentsContract.buildDocumentUri("com.android.externalstorage.documents", "primary:Download"));
        startActivityForResult(pick, PICK_RELEASE);
    }

    @Override protected void onActivityResult(int request, int result, Intent data) {
        super.onActivityResult(request, result, data);
        if (request != PICK_RELEASE || result != RESULT_OK || data == null || data.getData() == null) return;
        Uri selected = data.getData();
        String pin = pinField.getText().toString().trim();
        begin("正在校验发布库的 YAML 规则", gate -> {
            TemplatePreparation.Catalog opened = TemplatePreparation.importRelease(getApplicationContext(), selected, pin, gate);
            return () -> {
                installCatalog(opened);
                status.setText("模板库已验证，请选择版本");
            };
        });
    }

    private void installCatalog(TemplatePreparation.Catalog selected) {
        ArrayList<String> labels = new ArrayList<>();
        for (int i = 0; i < selected.entries.length(); i++) {
            JSONObject item = selected.entries.optJSONObject(i);
            if (item != null) labels.add(item.optString("selector"));
        }
        ArrayAdapter<String> adapter = new ArrayAdapter<>(this, android.R.layout.simple_spinner_item, labels);
        adapter.setDropDownViewResource(android.R.layout.simple_spinner_dropdown_item);
        versions.setAdapter(adapter);
        pinField.setText(selected.pin);
        library = selected;
    }

    private void prepare() {
        int chosen = versions.getSelectedItemPosition();
        if (library == null || chosen < 0 || source == null) return;
        TemplatePreparation.Catalog selected = library;
        Uri chosenSource = source;
        begin("正在绑定口播并运行 Go 模板验证节点", gate -> {
            JSONObject receipt = TemplatePreparation.prepare(getApplicationContext(), selected, chosen, chosenSource, gate);
            return () -> {
                checkpoint = receipt;
                if (stopAfterCommit) status.setText(status(receipt));
                else resumeAudio();
            };
        });
    }

    private void resumeJob() {
        if (!TemplatePreparation.hasTimedSpeech(getApplicationContext(), checkpoint)) {
            resumeAudio();
            return;
        }
        String job = checkpoint.optString("job");
        begin("正在用同源转录生成本机基础计划", gate -> {
            JSONObject receipt = TemplatePreparation.preparePlan(getApplicationContext(), job, gate);
            return () -> {
                checkpoint = receipt;
                status.setText(status(receipt));
            };
        });
    }

    private void resumeAudio() {
        if (checkpoint == null || !TemplatePreparation.TEMPLATE_VERIFIED.equals(checkpoint.optString("stage"))) return;
        String job = checkpoint.optString("job");
        begin("模板与口播已校验，正在提取同一原片的离线识别音频", gate -> {
            JSONObject receipt = TemplatePreparation.prepareAudio(getApplicationContext(), job, gate);
            return () -> {
                checkpoint = receipt;
                if (!stopAfterCommit && TemplatePreparation.hasTimedSpeech(getApplicationContext(), receipt)) resumeJob();
                else status.setText(status(receipt));
            };
        });
    }

    private static String status(JSONObject result) {
        String template = result.optString("template");
        if (TemplatePreparation.PLAN_VERIFIED.equals(result.optString("stage"))) {
            return "本机基础计划已就绪：" + template + "。尚未渲染，未生成成片。";
        }
        if (TemplatePreparation.AUDIO_VERIFIED.equals(result.optString("stage"))) {
            return "模板与口播的离线识别音频已就绪：" + template + "。需要同源转录才能规划，未生成成片。";
        }
        return "模板与口播已校验：" + template + "。同一原片的离线识别音频尚未就绪。";
    }

    private interface Task { Runnable execute(TemplatePreparation.CommitGate gate) throws Exception; }

    private void begin(String stage, Task task) {
        if (current != null) return;
        int id = ++generation;
        TemplatePreparation.CommitGate gate = new TemplatePreparation.CommitGate();
        currentGate = gate;
        stopAfterCommit = false;
        status.setText(stage);
        current = worker.submit(() -> {
            Runnable outcome;
            try {
                outcome = task.execute(gate);
            } catch (Exception e) {
                outcome = () -> status.setText("预检未通过：" + e.getMessage());
            }
            Runnable result = outcome;
            runOnUiThread(() -> {
                if (isDestroyed() || id != generation) return;
                current = null;
                currentGate = null;
                result.run();
                controls();
            });
        });
        controls();
    }

    private void cancel() {
        if (current == null) return;
        if (!currentGate.cancel()) {
            stopAfterCommit = true;
            status.setText("已验证的阶段正在保存，不会开启后续步骤");
            return;
        }
        generation++;
        current.cancel(true);
        current = null;
        currentGate = null;
        status.setText("已取消当前准备；已保存的原片与任务阶段不变");
        controls();
    }

    private void controls() {
        boolean idle = current == null;
        pinField.setEnabled(idle);
        importRelease.setEnabled(idle);
        versions.setEnabled(idle && library != null);
        prepare.setEnabled(idle && library != null && source != null);
        boolean readyToPlan = idle && TemplatePreparation.hasTimedSpeech(getApplicationContext(), checkpoint);
        boolean needsAudio = idle && checkpoint != null
                && TemplatePreparation.TEMPLATE_VERIFIED.equals(checkpoint.optString("stage"));
        resume.setText(readyToPlan ? "生成本机基础计划" : "继续上次任务的音频准备");
        resume.setVisibility(readyToPlan || needsAudio ? View.VISIBLE : View.GONE);
        cancel.setVisibility(idle ? View.GONE : View.VISIBLE);
    }

    @Override protected void onDestroy() {
        if (current != null && currentGate.cancel()) current.cancel(true);
        worker.shutdown();
        super.onDestroy();
    }
}
