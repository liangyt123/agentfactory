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
    private Button importRelease, prepare, cancel;
    private TextView status;
    private Uri source;
    private Future<?> current;
    private int generation;
    private TemplatePreparation.Catalog library;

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
        prepare = button(layout, R.id.prepare_template_job, "校验模板和口播", this::prepare);
        cancel = button(layout, R.id.cancel_template_job, "取消当前准备", this::cancel);
        status = new TextView(this);
        status.setId(R.id.template_status);
        layout.addView(status);
        setContentView(layout);
        begin("正在读取本机模板任务", () -> {
            TemplatePreparation.Catalog restored = TemplatePreparation.restoreRelease(getApplicationContext());
            JSONObject last = TemplatePreparation.last(getApplicationContext());
            return () -> {
                if (restored != null) installCatalog(restored);
                status.setText(last == null ? (restored == null ? "请选择冻结模板库" : "请选择模板版本")
                        : "上次预检：" + status(last));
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
        begin("正在校验发布库的 YAML 规则", () -> {
            TemplatePreparation.Catalog opened = TemplatePreparation.importRelease(getApplicationContext(), selected, pin);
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
        begin("正在绑定口播并运行 Go 模板验证节点", () -> {
            JSONObject receipt = TemplatePreparation.prepare(getApplicationContext(), selected, chosen, source);
            return () -> status.setText(status(receipt));
        });
    }

    private static String status(JSONObject result) {
        return "模板与口播已校验：" + result.optString("template")
                + "。尚缺本机转写和渲染，未生成成片。";
    }

    private interface Task { Runnable execute() throws Exception; }

    private void begin(String stage, Task task) {
        if (current != null) return;
        int id = ++generation;
        status.setText(stage);
        current = worker.submit(() -> {
            Runnable outcome;
            try {
                outcome = task.execute();
            } catch (Exception e) {
                outcome = () -> status.setText("预检未通过：" + e.getMessage());
            }
            Runnable result = outcome;
            runOnUiThread(() -> {
                if (isDestroyed() || id != generation) return;
                current = null;
                result.run();
                controls();
            });
        });
        controls();
    }

    private void cancel() {
        generation++;
        if (current != null) {
            current.cancel(true);
            current = null;
        }
        status.setText("已停止当前准备；已保存的原片与历史预检不变");
        controls();
    }

    private void controls() {
        boolean idle = current == null;
        pinField.setEnabled(idle);
        importRelease.setEnabled(idle);
        versions.setEnabled(idle && library != null);
        prepare.setEnabled(idle && library != null && source != null);
        cancel.setVisibility(idle ? View.GONE : View.VISIBLE);
    }

    @Override protected void onDestroy() {
        if (current != null) current.cancel(true);
        worker.shutdownNow();
        super.onDestroy();
    }
}
