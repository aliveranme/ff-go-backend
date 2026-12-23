package io.aliveranme.ff;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.ActivityNotFoundException;
import android.content.ContentResolver;
import android.content.Context;
import android.content.Intent;
import android.net.Uri;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.provider.DocumentsContract;
import android.view.View;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import com.xhtt.app.fzjh.sdk.AndroidSdkProvider;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.Proxy;
import java.net.SocketTimeoutException;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.atomic.AtomicReference;

import org.json.JSONException;
import org.json.JSONObject;

public final class SaveTransferActivity extends Activity {
    private static final String ZIP = "application/zip";
    private static final int EXPORT = 1;
    private static final int IMPORT = 2;
    private static final int MAX_ARCHIVE_BYTES = 96 * 1024 * 1024;
    private static final int MAX_RESPONSE_BYTES = 16 * 1024;
    private static final int CONNECT_TIMEOUT_MS = 5_000;
    private static final int READ_TIMEOUT_MS = 120_000;
    private static final Handler MAIN = new Handler(Looper.getMainLooper());

    // Keep the job and its result across activity recreation; hold only the resumed screen.
    private static Transfer activeTransfer;
    private static SaveTransferActivity foreground;
    private static String status = "";

    private Button exportButton;
    private Button importButton;
    private Button rechargeButton;
    private Button cancelButton;
    private TextView statusView;
    private Uri pendingImport;
    private AlertDialog importConfirmation;

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        setTitle("本地存档");

        int padding = Math.round(24 * getResources().getDisplayMetrics().density);
        LinearLayout layout = new LinearLayout(this);
        layout.setOrientation(LinearLayout.VERTICAL);
        layout.setPadding(padding, padding, padding, padding);

        exportButton = addButton(layout, "导出存档 ZIP", () -> chooseDocument(EXPORT));
        importButton = addButton(layout, "从 ZIP 导入存档", () -> chooseDocument(IMPORT));
        rechargeButton = addButton(layout, "本地充值（免费）", () -> LocalRecharge.showCatalog(this));
        statusView = new TextView(this);
        statusView.setAccessibilityLiveRegion(View.ACCESSIBILITY_LIVE_REGION_POLITE);
        layout.addView(statusView);
        cancelButton = addButton(layout, "取消传输", () -> {
            if (activeTransfer != null) {
                activeTransfer.phase.compareAndSet(Phase.CANCELLABLE, Phase.CANCELLED);
                render();
            }
        });

        ScrollView scroll = new ScrollView(this);
        scroll.addView(layout);
        setContentView(scroll);

        if (state != null) {
            if (state.getBoolean("transferring") && activeTransfer == null && status.isEmpty()) {
                status = "上次传输已中断。若当时正在导入，请先打开游戏核对存档。";
            }
            pendingImport = state.getParcelable("pendingImport");
            if (pendingImport != null) {
                confirmImport(pendingImport);
            }
        }
        render();
    }

    private Button addButton(LinearLayout layout, String text, Runnable action) {
        Button button = new Button(this);
        button.setText(text);
        button.setOnClickListener(view -> action.run());
        layout.addView(button);
        return button;
    }

    @Override
    protected void onResume() {
        super.onResume();
        foreground = this;
        render();
    }

    @Override
    protected void onPause() {
        if (foreground == this) {
            foreground = null;
        }
        super.onPause();
    }

    @Override
    protected void onSaveInstanceState(Bundle state) {
        super.onSaveInstanceState(state);
        state.putBoolean("transferring", activeTransfer != null);
        state.putParcelable("pendingImport", pendingImport);
    }

    @Override
    protected void onDestroy() {
        if (importConfirmation != null) {
            importConfirmation.dismiss();
        }
        super.onDestroy();
    }

    private void render() {
        Transfer transfer = activeTransfer;
        exportButton.setEnabled(transfer == null);
        importButton.setEnabled(transfer == null);
        rechargeButton.setEnabled(transfer == null);
        Phase phase = transfer == null ? Phase.FINALIZING : transfer.phase.get();
        cancelButton.setVisibility(phase == Phase.CANCELLABLE ? View.VISIBLE : View.GONE);
        String message = status;
        if (transfer != null) {
            if (phase == Phase.CANCELLED) {
                message = "正在取消传输…";
            } else if (transfer.importing) {
                message = phase == Phase.CANCELLABLE ? "正在读取存档 ZIP…" : "正在导入存档…";
            } else {
                message = "正在导出存档…";
            }
        }
        statusView.setText(message);
    }

    private void chooseDocument(int request) {
        if (activeTransfer != null) {
            return;
        }
        Intent intent;
        if (request == EXPORT) {
            intent = new Intent(Intent.ACTION_CREATE_DOCUMENT);
            intent.setType(ZIP);
            intent.putExtra(Intent.EXTRA_TITLE, "本地存档.zip");
        } else {
            intent = new Intent(Intent.ACTION_OPEN_DOCUMENT);
            intent.setType("*/*");
            intent.putExtra(Intent.EXTRA_MIME_TYPES, new String[]{
                    ZIP, "application/x-zip-compressed", "application/octet-stream"
            });
        }
        intent.addCategory(Intent.CATEGORY_OPENABLE);
        try {
            startActivityForResult(intent, request);
        } catch (ActivityNotFoundException | SecurityException error) {
            status = "无法打开系统文件选择器。";
            render();
        }
    }

    @Override
    protected void onActivityResult(int request, int result, Intent data) {
        super.onActivityResult(request, result, data);
        if (request != EXPORT && request != IMPORT) {
            return;
        }
        if (result != RESULT_OK) {
            status = "已取消。";
        } else {
            Uri uri = data == null ? null : data.getData();
            if (uri == null || !ContentResolver.SCHEME_CONTENT.equals(uri.getScheme())) {
                status = "文件选择器未返回可用的文件。";
            } else if (request == IMPORT) {
                confirmImport(uri);
            } else {
                startTransfer(uri, false);
            }
        }
        render();
    }

    private void confirmImport(Uri uri) {
        pendingImport = uri;
        importConfirmation = new AlertDialog.Builder(this)
                .setTitle("确认导入存档？")
                .setMessage("导入会用 ZIP 替换当前账号的存档位和钱包余额，未包含的存档位会被清空。请先退出游戏，再确认导入。")
                .setNegativeButton("取消", (dialog, which) -> cancelImport())
                .setOnCancelListener(dialog -> cancelImport())
                .setPositiveButton("确认导入", (dialog, which) -> {
                    pendingImport = null;
                    startTransfer(uri, true);
                })
                .show();
    }

    private void cancelImport() {
        pendingImport = null;
        status = "已取消导入。";
        render();
    }

    private void startTransfer(Uri uri, boolean importing) {
        if (activeTransfer != null) {
            return;
        }
        Transfer transfer = new Transfer(getApplicationContext(), uri, importing);
        activeTransfer = transfer;
        render();
        new Thread(transfer, "ff-save-transfer").start();
    }

    private static void renderForeground() {
        if (foreground != null) {
            foreground.render();
        }
    }

    private enum Phase { CANCELLABLE, CANCELLED, FINALIZING }

    private static final class Transfer implements Runnable {
        private final Context context;
        private final Uri uri;
        private final boolean importing;
        private final AtomicReference<Phase> phase = new AtomicReference<>(Phase.CANCELLABLE);

        Transfer(Context context, Uri uri, boolean importing) {
            this.context = context;
            this.uri = uri;
            this.importing = importing;
        }

        @Override
        public void run() {
            boolean completed = false;
            String message;
            try {
                checkCancelled();
                String account = accountId();
                if (importing) {
                    message = importArchive(account);
                } else {
                    exportArchive(account);
                    enterFinalPhase();
                    message = "存档 ZIP 已导出。";
                }
                completed = true;
            } catch (TransferException error) {
                message = error.getMessage();
            } catch (SocketTimeoutException error) {
                message = importing && phase.get() == Phase.FINALIZING
                        ? "导入等待超时，结果未确认。请先打开游戏核对存档。"
                        : "连接本地服务超时，请稍后重试。";
            } catch (IOException | RuntimeException error) {
                message = importing && phase.get() == Phase.FINALIZING
                        ? "导入连接中断或响应无法读取，结果未确认。请先打开游戏核对存档。"
                        : (importing ? "无法读取所选 ZIP 或暂存文件。" : "无法连接本地服务或写入所选位置。");
            }
            if (phase.getAndSet(Phase.FINALIZING) == Phase.CANCELLED) {
                message = "已取消传输。";
            }
            if (!importing && !completed && !deleteExportDocument()) {
                message += " 所选位置可能留有未完成的文件。";
            }
            String result = message;
            MAIN.post(() -> {
                activeTransfer = null;
                status = result;
                renderForeground();
            });
        }

        private void checkCancelled() throws TransferException {
            if (phase.get() == Phase.CANCELLED) {
                throw new TransferException("已取消传输。");
            }
        }

        private void enterFinalPhase() throws TransferException {
            if (!phase.compareAndSet(Phase.CANCELLABLE, Phase.FINALIZING)) {
                checkCancelled();
            }
            MAIN.post(SaveTransferActivity::renderForeground);
        }

        private void exportArchive(String account) throws IOException {
            HttpURLConnection connection = open("save_export_archive", account, ZIP);
            try {
                checkCancelled();
                checkResponse(connection);
                String contentType = connection.getContentType();
                int length = connection.getContentLength();
                if (!ZIP.equalsIgnoreCase(contentType) || length == 0) {
                    throw new TransferException("本地服务未返回存档 ZIP。");
                }
                if (length > MAX_ARCHIVE_BYTES) {
                    throw new TransferException("存档超过 96 MiB，无法导出。");
                }
                checkCancelled();
                try (InputStream input = connection.getInputStream();
                     OutputStream output = context.getContentResolver().openOutputStream(uri)) {
                    if (output == null) {
                        throw new TransferException("无法写入所选位置。");
                    }
                    int size = copy(input, output, MAX_ARCHIVE_BYTES, "存档超过 96 MiB，无法导出。");
                    if (size == 0 || (length >= 0 && size != length)) {
                        throw new TransferException("本地服务返回的存档不完整。");
                    }
                }
            } finally {
                connection.disconnect();
            }
        }

        private String importArchive(String account) throws IOException {
            File archive = File.createTempFile("save-import-", ".zip", context.getCacheDir());
            try {
                // Stage a bounded copy before making the restore request, then send its exact length.
                int size;
                try (InputStream input = context.getContentResolver().openInputStream(uri);
                     OutputStream output = new FileOutputStream(archive)) {
                    if (input == null) {
                        throw new TransferException("无法读取所选 ZIP。");
                    }
                    size = copy(input, output, MAX_ARCHIVE_BYTES, "所选 ZIP 超过 96 MiB。");
                    if (size == 0) {
                        throw new TransferException("所选 ZIP 是空文件。");
                    }
                }

                HttpURLConnection connection = open("save_import_archive", account, "application/json");
                try (InputStream input = new FileInputStream(archive)) {
                    connection.setDoOutput(true);
                    connection.setRequestProperty("Content-Type", ZIP);
                    connection.setFixedLengthStreamingMode(size);
                    // Once sending starts, cancellation could race a committed restore.
                    enterFinalPhase();
                    try (OutputStream output = connection.getOutputStream()) {
                        copy(input, output, size, "无法读取完整的暂存 ZIP。");
                    }
                    checkResponse(connection);
                    return readImportResult(connection, account);
                } finally {
                    connection.disconnect();
                }
            } finally {
                archive.delete();
            }
        }

        private String readImportResult(HttpURLConnection connection, String account) throws IOException {
            ByteArrayOutputStream response = new ByteArrayOutputStream();
            try (InputStream input = connection.getInputStream()) {
                copy(input, response, MAX_RESPONSE_BYTES, "导入响应过大，结果未确认。请先打开游戏核对存档。");
            }
            try {
                JSONObject body = new JSONObject(new String(response.toByteArray(), StandardCharsets.UTF_8));
                int errorCode = body.getInt("errcode");
                if (errorCode != 0) {
                    throw new TransferException("本地服务未能导入存档（错误码 " + errorCode + "）。");
                }
                JSONObject data = body.getJSONObject("data");
                if (!account.equals(data.getString("accountId")) || data.getJSONArray("restored").length() == 0) {
                    throw new JSONException("Unexpected restore result");
                }
                return "导入完成。请重新打开游戏查看存档。";
            } catch (JSONException error) {
                throw new TransferException("导入响应无法识别，结果未确认。请先打开游戏核对存档。");
            }
        }

        private void checkResponse(HttpURLConnection connection) throws IOException {
            int code = connection.getResponseCode();
            if (code == HttpURLConnection.HTTP_OK) {
                return;
            }
            if (code < 0) {
                throw new IOException("Missing HTTP status");
            }
            String reason;
            switch (code) {
                case 409:
                    reason = "存档角色与当前账号冲突";
                    break;
                case 413:
                    reason = "存档超过大小或文件数量限制";
                    break;
                case 415:
                    reason = "本地服务不接受该文件格式";
                    break;
                case 422:
                    reason = importing ? "ZIP 无有效存档，或存档已损坏" : "当前账号没有可导出的角色存档";
                    break;
                default:
                    reason = "本地服务未能" + (importing ? "导入" : "导出") + "存档";
                    break;
            }
            throw new TransferException(reason + "（HTTP " + code + "）。");
        }

        private int copy(InputStream input, OutputStream output, int limit, String limitMessage) throws IOException {
            byte[] buffer = new byte[32 * 1024];
            int total = 0;
            while (true) {
                checkCancelled();
                int count = input.read(buffer, 0, Math.min(buffer.length, limit - total + 1));
                if (count == -1) {
                    return total;
                }
                if (count > limit - total) {
                    throw new TransferException(limitMessage);
                }
                checkCancelled();
                output.write(buffer, 0, count);
                total += count;
            }
        }

        private boolean deleteExportDocument() {
            try {
                return DocumentsContract.deleteDocument(context.getContentResolver(), uri);
            } catch (IOException | RuntimeException error) {
                return false;
            }
        }
    }

    private static String accountId() throws TransferException {
        String account;
        try {
            account = AndroidSdkProvider.getIdfv();
        } catch (LinkageError | RuntimeException error) {
            account = null;
        }
        if (account == null || account.trim().isEmpty()) {
            throw new TransferException("无法获取当前安装的账号标识。请先打开游戏进入账号后重试。");
        }
        return account.trim();
    }

    private static HttpURLConnection open(String route, String account, String accept) throws IOException {
        URL endpoint = new URL(BootstrapApplication.LOCAL_URL + "api/v5/" + route);
        HttpURLConnection connection = (HttpURLConnection) endpoint.openConnection(Proxy.NO_PROXY);
        connection.setInstanceFollowRedirects(false);
        connection.setConnectTimeout(CONNECT_TIMEOUT_MS);
        connection.setReadTimeout(READ_TIMEOUT_MS);
        connection.setUseCaches(false);
        connection.setRequestMethod("POST");
        connection.setRequestProperty("uuid", account);
        connection.setRequestProperty("Accept", accept);
        connection.setRequestProperty("Accept-Encoding", "identity");
        return connection;
    }

    private static final class TransferException extends IOException {
        TransferException(String message) {
            super(message);
        }
    }
}
