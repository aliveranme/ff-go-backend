package io.aliveranme.ff;

import android.app.Activity;
import android.app.AlertDialog;
import android.util.Log;
import android.widget.Toast;

import com.xhtt.app.fzjh.jni.JniNative;
import com.xhtt.app.fzjh.sdk.AndroidSdkProvider;
import com.xhtt.app.fzjh.sdk.MultPayInterface;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.Proxy;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.util.UUID;
import java.util.concurrent.atomic.AtomicBoolean;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

final class LocalRecharge implements MultPayInterface {
    private static final String TAG = "FFRecharge";
    private static final AtomicBoolean PROCESSING = new AtomicBoolean();

    @Override
    public void init(Activity activity) {
    }

    @Override
    public void pay(Activity activity, String product) {
        if (activity == null) {
            return;
        }
        try {
            perform(activity, AndroidSdkProvider.getIdfv(), JniNative.GetUserValue("userid"), product, true);
        } catch (RuntimeException | LinkageError error) {
            Log.w(TAG, "Cannot read the current character", error);
            activity.runOnUiThread(() -> AndroidSdkProvider.Purchase_CallFunc("4"));
        }
    }

    static void showCatalog(Activity activity) {
        if (!PROCESSING.compareAndSet(false, true)) {
            return;
        }
        new Thread(() -> {
            try {
                String account = AndroidSdkProvider.getIdfv();
                if (account == null || account.isEmpty()) {
                    finishCatalog(activity, "请先进入游戏并创建角色", null);
                    return;
                }
                HttpURLConnection connection = connect("GET", account);
                JSONObject response;
                try {
                    response = readResponse(connection);
                } finally {
                    connection.disconnect();
                }
                if (response.getInt("errcode") != 0) {
                    finishCatalog(activity, response.optString("errmsg", "无法读取充值目录"), null);
                    return;
                }
                JSONObject data = response.getJSONObject("data");
                String role = data.getString("userid");
                String name = data.optString("name", "当前角色");
                JSONArray list = data.getJSONArray("list");
                String[] keys = new String[list.length()];
                String[] labels = new String[list.length()];
                for (int i = 0; i < list.length(); i++) {
                    JSONObject product = list.getJSONObject(i);
                    keys[i] = product.getString("key");
                    labels[i] = product.getString("name") + " · " + product.getString("dsc");
                }
                finishCatalog(activity, null, () -> new AlertDialog.Builder(activity)
                        .setTitle("为 " + name + " 免费充值")
                        .setItems(labels, (dialog, which) -> perform(activity, account, role, keys[which], false))
                        .setNegativeButton("取消", null)
                        .show());
            } catch (IOException | JSONException | RuntimeException | LinkageError failure) {
                Log.w(TAG, "Could not load the local recharge catalog", failure);
                finishCatalog(activity, "无法读取充值目录", null);
            }
        }, "ff-recharge-catalog").start();
    }

    private static void finishCatalog(Activity activity, String error, Runnable show) {
        activity.runOnUiThread(() -> {
            PROCESSING.set(false);
            if (activity.isFinishing() || activity.isDestroyed()) {
                return;
            }
            if (show != null) {
                show.run();
            } else {
                Toast.makeText(activity, error, Toast.LENGTH_SHORT).show();
            }
        });
    }

    private static void perform(Activity activity, String account, String role, String product, boolean fromGame) {
        if (!PROCESSING.compareAndSet(false, true)) {
            return;
        }
        String orderID = UUID.randomUUID().toString();
        new Thread(() -> {
            String error;
            try {
                error = submit(account, role, product, orderID);
            } catch (IOException | JSONException | RuntimeException failure) {
                Log.w(TAG, "Local recharge request failed", failure);
                error = "本地服务暂时不可用，请查看角色余额";
            }
            String result = error;
            activity.runOnUiThread(() -> {
                PROCESSING.set(false);
                if (activity.isFinishing() || activity.isDestroyed()) {
                    return;
                }
                if (result != null || !fromGame) {
                    Toast.makeText(activity, result == null ? "本地充值已到账" : result, Toast.LENGTH_SHORT).show();
                }
                if (fromGame) {
                    AndroidSdkProvider.Purchase_CallFunc(result == null ? "5" : "4");
                }
            });
        }, "ff-recharge").start();
    }

    private static String submit(String account, String role, String product, String orderID)
            throws IOException, JSONException {
        if (account == null || account.isEmpty() || role == null || role.isEmpty()) {
            return "请先进入角色";
        }
        byte[] body = new JSONObject()
                .put("product", product)
                .put("order_id", orderID)
                .toString().getBytes(StandardCharsets.UTF_8);
        try {
            return request(account, role, body, orderID);
        } catch (IOException | JSONException firstAttempt) {
            return request(account, role, body, orderID);
        }
    }

    private static HttpURLConnection connect(String method, String account) throws IOException {
        URL endpoint = new URL(BootstrapApplication.LOCAL_URL + "local/recharge");
        HttpURLConnection connection = (HttpURLConnection) endpoint.openConnection(Proxy.NO_PROXY);
        connection.setInstanceFollowRedirects(false);
        connection.setRequestMethod(method);
        connection.setRequestProperty("uuid", account);
        connection.setConnectTimeout(5000);
        connection.setReadTimeout(15000);
        connection.setUseCaches(false);
        return connection;
    }

    private static String request(String account, String role, byte[] body, String orderID)
            throws IOException, JSONException {
        HttpURLConnection connection = connect("POST", account);
        try {
            connection.setRequestProperty("Content-Type", "application/json; charset=utf-8");
            connection.setRequestProperty("userid", role);
            connection.setFixedLengthStreamingMode(body.length);
            connection.setDoOutput(true);
            try (OutputStream output = connection.getOutputStream()) {
                output.write(body);
            }
            JSONObject response = readResponse(connection);
            if (response.getInt("errcode") != 0) {
                return response.optString("errmsg", "本地充值失败");
            }
            JSONObject order = response.getJSONObject("data");
            if (!"completed".equals(order.getString("status")) || !orderID.equals(order.getString("order_id"))) {
                throw new IOException("Local recharge response did not match the order");
            }
            return null;
        } finally {
            connection.disconnect();
        }
    }

    private static JSONObject readResponse(HttpURLConnection connection) throws IOException, JSONException {
        if (connection.getResponseCode() != HttpURLConnection.HTTP_OK) {
            throw new IOException("Unexpected local recharge response");
        }
        try (InputStream input = connection.getInputStream()) {
            ByteArrayOutputStream body = new ByteArrayOutputStream();
            byte[] buffer = new byte[4096];
            for (int read; (read = input.read(buffer)) != -1;) {
                if (body.size() + read > 16 * 1024) {
                    throw new IOException("Local recharge response too large");
                }
                body.write(buffer, 0, read);
            }
            return new JSONObject(new String(body.toByteArray(), StandardCharsets.UTF_8));
        }
    }
}
