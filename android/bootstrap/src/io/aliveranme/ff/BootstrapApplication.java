package io.aliveranme.ff;

import android.app.ActivityManager;
import android.app.Application;
import android.content.Context;
import android.os.Build;
import android.os.Process;
import android.os.SystemClock;
import android.util.Log;

import com.xhtt.app.fzjh.TaptapApp;
import com.xhtt.app.fzjh.sdk.AndroidSdkProvider;

import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.InetSocketAddress;
import java.net.ServerSocket;
import java.net.Socket;
import java.util.List;

/**
 * Project-owned Android bootstrap for the Go single-player backend.
 *
 * The build registers this Application in the single-player manifest. The
 * loopback listener accepts startup requests while the Go server initializes.
 */
public final class BootstrapApplication extends TaptapApp {
    private static final String TAG = "FFBoot";
    private static final int GATE_PORT = 7901;
    private static final int SERVER_PORT = 7902;
    static final String LOCAL_URL = "http://127.0.0.1:" + GATE_PORT + "/";
    private static final long SERVER_WAIT_MS = 90_000L;
    private static boolean gateStarted;
    private boolean mainProcess;

    @Override
    protected void attachBaseContext(Context base) {
        super.attachBaseContext(base);
        mainProcess = getPackageName().equals(processName(base));
        if (mainProcess) {
            startGate();
        }
    }

    @Override
    public void onCreate() {
        super.onCreate();
        if (!mainProcess) {
            return;
        }
        AndroidSdkProvider.setAppActivityLifeCycle(null);
        AndroidSdkProvider.setPayInstance(new LocalRecharge());
        startServer(this);
    }

    private static String processName(Context context) {
        if (Build.VERSION.SDK_INT >= 28) {
            return Application.getProcessName();
        }
        ActivityManager manager = (ActivityManager) context.getSystemService(Context.ACTIVITY_SERVICE);
        if (manager != null) {
            List<ActivityManager.RunningAppProcessInfo> processes = manager.getRunningAppProcesses();
            if (processes != null) {
                for (ActivityManager.RunningAppProcessInfo info : processes) {
                    if (info.pid == Process.myPid()) {
                        return info.processName;
                    }
                }
            }
        }
        return context.getPackageName();
    }

    private static void log(String message) {
        Log.e(TAG, message);
    }

    private static synchronized void startGate() {
        if (gateStarted) {
            return;
        }
        gateStarted = true;
        bindGate(0);
    }

    private static void bindGate(final int attempt) {
        try {
            ServerSocket server = new ServerSocket();
            server.setReuseAddress(true);
            server.bind(new InetSocketAddress("127.0.0.1", GATE_PORT), 32);
            Log.i(TAG, "gate listening on 127.0.0.1:" + GATE_PORT + " -> " + SERVER_PORT
                    + (attempt == 0 ? "" : " (retry " + attempt + ")"));
            Thread accept = new Thread(() -> acceptLoop(server), "ff-gate");
            accept.setDaemon(true);
            accept.start();
        } catch (Throwable error) {
            log("gate bind failed on " + GATE_PORT + " (attempt " + attempt + "): " + error);
            if (attempt >= 20) {
                return;
            }
            Thread retry = new Thread(() -> {
                try {
                    Thread.sleep(250L);
                } catch (InterruptedException ignored) {
                    return;
                }
                bindGate(attempt + 1);
            }, "ff-gate-bind");
            retry.setDaemon(true);
            retry.start();
        }
    }

    private static void acceptLoop(ServerSocket server) {
        while (true) {
            try {
                Socket client = server.accept();
                Thread connection = new Thread(() -> relay(client), "ff-gate-conn");
                connection.setDaemon(true);
                connection.start();
            } catch (Throwable error) {
                log("gate accept loop stopped: " + error);
                return;
            }
        }
    }

    private static void relay(Socket client) {
        Socket upstream = null;
        try {
            client.setTcpNoDelay(true);
            long deadline = SystemClock.elapsedRealtime() + SERVER_WAIT_MS;
            while (SystemClock.elapsedRealtime() < deadline) {
                try {
                    upstream = new Socket();
                    upstream.setTcpNoDelay(true);
                    upstream.connect(new InetSocketAddress("127.0.0.1", SERVER_PORT), 500);
                    break;
                } catch (Throwable ignored) {
                    closeQuietly(upstream);
                    upstream = null;
                    Thread.sleep(100L);
                }
            }
            if (upstream == null) {
                log("server did not listen on " + SERVER_PORT + " before timeout");
                return;
            }
            final Socket fromClient = client;
            final Socket toServer = upstream;
            Thread back = new Thread(() -> {
                try {
                    pump(toServer, fromClient);
                    fromClient.shutdownOutput();
                } catch (IOException error) {
                    closeQuietly(fromClient);
                    closeQuietly(toServer);
                }
            }, "ff-gate-back");
            back.setDaemon(true);
            back.start();
            pump(fromClient, toServer);
            toServer.shutdownOutput();
            back.join();
        } catch (IOException | InterruptedException error) {
            log("gate relay failed: " + error);
        } finally {
            closeQuietly(client);
            closeQuietly(upstream);
        }
    }

    private static void pump(Socket in, Socket out) throws IOException {
        byte[] buffer = new byte[16 * 1024];
        InputStream input = in.getInputStream();
        OutputStream output = out.getOutputStream();
        int read;
        while ((read = input.read(buffer)) >= 0) {
            if (read == 0) {
                continue;
            }
            output.write(buffer, 0, read);
            output.flush();
        }
    }

    private static void closeQuietly(Socket socket) {
        if (socket == null) {
            return;
        }
        try {
            socket.close();
        } catch (Throwable ignored) {
        }
    }

    private static void startServer(Context context) {
        Thread thread = new Thread(() -> launch(context), "ff-server-launch");
        thread.setDaemon(true);
        thread.start();
    }

    private static void launch(Context context) {
        try {
            File files = context.getFilesDir();
            File root = new File(files, "ff-backend");
            File config = new File(root, "config");
            File data = new File(root, "data");
            if (!config.isDirectory() && !config.mkdirs()) {
                log("cannot create " + config);
                return;
            }
            migrateDataDirectory(files, data);
            if (!data.isDirectory() && !data.mkdirs()) {
                log("cannot create " + data);
                return;
            }
            File protocol = new File(config, "protocol.json");
            if (!protocol.isFile()) {
                File pending = new File(config, "protocol.json.tmp");
                try (InputStream input = context.getAssets().open("ff-protocol.json");
                     OutputStream output = new FileOutputStream(pending)) {
                    byte[] buffer = new byte[4096];
                    int read;
                    while ((read = input.read(buffer)) >= 0) {
                        output.write(buffer, 0, read);
                    }
                }
                if (!pending.renameTo(protocol)) {
                    throw new IOException("Could not store the protocol configuration");
                }
            }

            File executable = new File(context.getApplicationInfo().nativeLibraryDir, "libffserver.so");
            File logFile = new File(files, "ff-backend.log");
            ProcessBuilder builder = new ProcessBuilder(executable.getAbsolutePath());
            builder.directory(root);
            builder.redirectErrorStream(true);
            builder.environment().put("FF_ENV", "prod");
            builder.environment().put("FF_SINGLE_PLAYER", "1");
            builder.environment().put("FF_HTTP_ADDR", "127.0.0.1:" + SERVER_PORT);
            builder.environment().put("FF_BACKEND_HOST", LOCAL_URL);
            builder.environment().put("FF_SOCKET_HOST", "127.0.0.1:" + GATE_PORT);
            builder.environment().put("FF_DATA_DIR", data.getAbsolutePath());
            builder.environment().put("FF_PROTOCOL_CONFIG", protocol.getAbsolutePath());
            try (OutputStream logOutput = new FileOutputStream(logFile, true)) {
                java.lang.Process server = builder.start();
                Log.i(TAG, "Started " + executable.getName());
                try (InputStream serverOutput = server.getInputStream()) {
                    byte[] buffer = new byte[8192];
                    for (int read; (read = serverOutput.read(buffer)) != -1;) {
                        logOutput.write(buffer, 0, read);
                    }
                }
                Log.i(TAG, "Go server exited with code " + server.waitFor());
            }
        } catch (Throwable error) {
            log("server launch failed: " + error);
        }
    }

    private static void migrateDataDirectory(File files, File target) throws IOException {
        if (target.exists()) {
            return;
        }
        for (String path : new String[]{"ff-backend/ff-data", "jhserver/ff-data"}) {
            File previous = new File(files, path);
            if (new File(previous, "game.db").isFile()) {
                if (!previous.renameTo(target)) {
                    throw new IOException("Could not migrate the existing game data");
                }
                return;
            }
        }
    }
}
