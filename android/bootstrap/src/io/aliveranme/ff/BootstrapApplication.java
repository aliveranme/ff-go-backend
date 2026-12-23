package io.aliveranme.ff;

import android.app.Application;
import com.xhtt.app.fzjh.TaptapApp;
import android.content.Context;
import android.os.Build;
import android.util.Log;

import java.io.File;
import java.io.FileOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.InetSocketAddress;
import java.net.ServerSocket;
import java.net.Socket;
import java.util.zip.ZipEntry;
import java.util.zip.ZipFile;

/**
 * Project-owned Android bootstrap for the Go single-player backend.
 *
 * The official APK has no Application subclass and no local-server hook. This
 * class is injected by tools/build-singleplayer.ps1 and becomes
 * android:name in AndroidManifest.xml. It owns 7901 early (the client connects
 * before Lua starts), forwards byte streams to 7902, and starts the Go shim
 * from nativeLibraryDir.
 */
public final class BootstrapApplication extends TaptapApp {
    private static final String TAG = "FFBOOT";
    private static final int GATE_PORT = 7901;
    private static final int SERVER_PORT = 7902;
    private static final long SERVER_WAIT_MS = 90_000L;
    private static boolean gateStarted;

    @Override
    protected void attachBaseContext(Context base) {
        super.attachBaseContext(base);
        startGate();
    }

    @Override
    public void onCreate() {
        super.onCreate();
        startServer(this);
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
            log("gate listening on 127.0.0.1:" + GATE_PORT + " -> " + SERVER_PORT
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
            long deadline = System.currentTimeMillis() + SERVER_WAIT_MS;
            while (System.currentTimeMillis() < deadline) {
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
                } catch (Throwable error) {
                    log("gate back pump: " + error);
                } finally {
                    closeQuietly(fromClient);
                    closeQuietly(toServer);
                }
            }, "ff-gate-back");
            back.setDaemon(true);
            back.start();
            pump(fromClient, toServer);
        } catch (Throwable error) {
            log("gate relay failed: " + error);
        } finally {
            closeQuietly(client);
            closeQuietly(upstream);
        }
    }

    private static void pump(Socket in, Socket out) throws Exception {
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

    // x86_64 emulators such as MuMu advertise arm64 through Houdini, but a Go
    // arm64 binary cannot survive that translator. Prefer the host CPU ABI and
    // extract the matching Go payload from the APK ourselves.
    private static File executableFor(Context context, String abi) throws Exception {
        if (abi != null && abi.startsWith("x86")) {
            File targetDir = new File(new File(context.getFilesDir(), "jhserver"), "native");
            if (!targetDir.isDirectory() && !targetDir.mkdirs()) {
                throw new IllegalStateException("cannot create " + targetDir);
            }
            File shim = new File(targetDir, "libpybin.so");
            File server = new File(targetDir, "libffserver.so");
            extractApkEntry(context, "lib/x86_64/libpybin.so", shim);
            extractApkEntry(context, "lib/x86_64/libffserver.so", server);
            if (!shim.setExecutable(true) || !server.setExecutable(true)) {
                log("setExecutable failed for " + targetDir);
            }
            return shim;
        }
        // Android's nativeLibraryDir is the only executable path for an app
        // under W^X; copying ELF files into files/ gets EACCES on exec.
        return new File(context.getApplicationInfo().nativeLibraryDir, "libpybin.so");
    }

    private static void copyFile(File source, File target) throws Exception {
        try (java.io.InputStream input = new java.io.FileInputStream(source);
             java.io.FileOutputStream output = new java.io.FileOutputStream(target)) {
            byte[] buffer = new byte[8192];
            int read;
            while ((read = input.read(buffer)) >= 0) {
                output.write(buffer, 0, read);
            }
        }
    }

    private static void extractApkEntry(Context context, String name, File target) throws Exception {
        try (ZipFile zip = new ZipFile(context.getPackageCodePath())) {
            ZipEntry entry = zip.getEntry(name);
            if (entry == null) {
                throw new IllegalStateException("missing APK entry " + name);
            }
            try (InputStream input = zip.getInputStream(entry);
                 java.io.FileOutputStream output = new java.io.FileOutputStream(target)) {
                byte[] buffer = new byte[8192];
                int read;
                while ((read = input.read(buffer)) >= 0) {
                    output.write(buffer, 0, read);
                }
            }
        }
    }

    private static void startServer(Context context) {
        Thread thread = new Thread(() -> launch(context), "ff-server-launch");
        thread.setDaemon(true);
        thread.start();
    }

    private static void launch(Context context) {
        try {
            File root = new File(context.getFilesDir(), "jhserver");
            File config = new File(root, "config");
            File data = new File(root, "ff-data");
            if (!config.isDirectory() && !config.mkdirs()) {
                log("cannot create " + config);
                return;
            }
            if (!data.isDirectory() && !data.mkdirs()) {
                log("cannot create " + data);
                return;
            }
            File protocol = new File(config, "protocol.json");
            if (!protocol.isFile()) {
                try (InputStream input = context.getAssets().open("ff-protocol.json");
                     OutputStream output = new FileOutputStream(protocol)) {
                    byte[] buffer = new byte[4096];
                    int read;
                    while ((read = input.read(buffer)) >= 0) {
                        output.write(buffer, 0, read);
                    }
                }
            }

            File executable = executableFor(context, Build.CPU_ABI);
            if (!executable.isFile()) {
                log("missing " + executable + " (extractNativeLibs must be true)");
                return;
            }
            File logFile = new File(context.getFilesDir(), "jhserver.log");
            File tmp = new File(context.getFilesDir(), "tmp");
            if (!tmp.isDirectory() && !tmp.mkdirs()) {
                log("cannot create " + tmp);
                return;
            }
            ProcessBuilder builder = new ProcessBuilder(executable.getAbsolutePath());
            builder.redirectErrorStream(true);
            builder.redirectOutput(ProcessBuilder.Redirect.appendTo(logFile));
            // The shim treats dirname(TMPDIR) as the app files directory.
            builder.environment().put("TMPDIR", tmp.getAbsolutePath());
            builder.start();
            log("started " + executable);
        } catch (Throwable error) {
            log("server launch failed: " + error);
        }
    }
}
