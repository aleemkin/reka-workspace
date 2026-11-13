package `in`.aleemk.reka

import android.app.*
import android.content.Intent
import android.net.Uri
import android.os.*
import io.flutter.plugin.common.MethodChannel
import org.json.JSONObject
import java.net.*
import java.security.MessageDigest
import java.security.SecureRandom
import android.util.Base64
import java.io.ByteArrayOutputStream
import java.util.concurrent.Executors

/** Ephemeral, user-started OAuth listener. No provider credentials are written to disk. */
class ChatGPTAuthService : Service() {
    companion object {
        private var pending: MethodChannel.Result? = null
        private var arguments: Map<*, *>? = null
        @Synchronized fun start(activity: Activity, args: Map<*, *>, result: MethodChannel.Result) {
            if (pending != null) { result.error("busy", "A ChatGPT connection is already in progress.", null); return }
            pending = result; arguments = args
            try { if (Build.VERSION.SDK_INT >= 26) activity.startForegroundService(Intent(activity, ChatGPTAuthService::class.java)) else activity.startService(Intent(activity, ChatGPTAuthService::class.java)) }
            catch (e: Exception) { pending = null; arguments = null; result.error("browser_unavailable", "Could not start secure sign-in.", null) }
        }
        @Synchronized private fun finish(value: Map<String, Any?>?, error: String? = null) {
            val result = pending; pending = null; arguments = null
            Handler(Looper.getMainLooper()).post {
                if (error == null) result?.success(value)
                else result?.error("chatgpt_sign_in", error, null)
            }
        }
    }
    private val executor = Executors.newSingleThreadExecutor()
    private var listener: ServerSocket? = null
    override fun onBind(intent: Intent?) = null
    override fun onCreate() {
        super.onCreate()
        val manager = getSystemService(NotificationManager::class.java)
        if (Build.VERSION.SDK_INT >= 26) manager.createNotificationChannel(NotificationChannel("chatgpt_auth", "ChatGPT connection", NotificationManager.IMPORTANCE_LOW))
        val cancel = PendingIntent.getService(this, 1, Intent(this, ChatGPTAuthService::class.java).setAction("cancel"), PendingIntent.FLAG_IMMUTABLE)
        val notification = if (Build.VERSION.SDK_INT >= 26) Notification.Builder(this, "chatgpt_auth") else Notification.Builder(this)
        startForeground(1042, notification.setSmallIcon(android.R.drawable.ic_lock_lock)
            .setContentTitle("Connecting ChatGPT").setContentText("Complete sign-in in your browser. Expires in 10 minutes.")
            .addAction(Notification.Action.Builder(null, "Cancel", cancel).build()).setOngoing(true).build())
    }
    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == "cancel") { finish(null, "Sign-in cancelled."); stopSelf(); return START_NOT_STICKY }
        val args = arguments ?: run { stopSelf(); return START_NOT_STICKY }
        executor.execute {
            try { authorize(args) } catch (e: Exception) { finish(null, "ChatGPT sign-in could not finish. Please reconnect.") }
            finally { listener?.close(); stopSelf() }
        }
        return START_NOT_STICKY
    }
    private fun random(): String { val b = ByteArray(32); SecureRandom().nextBytes(b); return Base64.encodeToString(b, Base64.URL_SAFE or Base64.NO_WRAP or Base64.NO_PADDING) }
    private fun authorize(args: Map<*, *>) {
        val state = random(); val verifier = random()
        val challenge = Base64.encodeToString(MessageDigest.getInstance("SHA-256").digest(verifier.toByteArray(Charsets.US_ASCII)), Base64.URL_SAFE or Base64.NO_WRAP or Base64.NO_PADDING)
        val client = args["client_id"] as? String ?: throw IllegalArgumentException()
        val nonce = args["nonce"] as? String ?: throw IllegalArgumentException()
        val host = args["phone_host_id"] as? String ?: throw IllegalArgumentException()
        val socket = ServerSocket(0, 4, InetAddress.getByName("127.0.0.1")); listener = socket
        val redirect = "http://127.0.0.1:${socket.localPort}/auth/callback"
        val auth = Uri.parse("https://auth.openai.com/api/accounts/authorize").buildUpon()
            .appendQueryParameter("client_id", client).appendQueryParameter("ext_agent_host_id", host)
            .appendQueryParameter("response_type", "code").appendQueryParameter("redirect_uri", redirect)
            .appendQueryParameter("scope", "openid profile email offline_access resource.invoke chatgpt.tokens.use.direct")
            .appendQueryParameter("resource", "https://api.openai.com/v1").appendQueryParameter("state", state)
            .appendQueryParameter("nonce", nonce).appendQueryParameter("code_challenge_method", "S256")
            .appendQueryParameter("code_challenge", challenge)
        if (client == "dynamic_agent_client") auth.appendQueryParameter("agent_name_hint", "Reka")
        startActivity(Intent(Intent.ACTION_VIEW, auth.build()).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        val deadline = System.currentTimeMillis() + 600_000
        while (System.currentTimeMillis() < deadline) {
            socket.soTimeout = (deadline - System.currentTimeMillis()).toInt().coerceAtLeast(1)
            socket.accept().use { incoming ->
                incoming.soTimeout = 5000
                val input = incoming.getInputStream()
                val bytes = ArrayList<Byte>()
                while (bytes.size < 16384) { val b = input.read(); if (b == -1 || b == 10) break; bytes.add(b.toByte()) }
                val line = bytes.toByteArray().toString(Charsets.US_ASCII).trim().split(" ")
                val callback = if (line.size >= 2) Uri.parse("http://127.0.0.1" + line[1]) else Uri.EMPTY
                if (line.firstOrNull() != "GET" || callback.path != "/auth/callback" || callback.getQueryParameter("state") != state) {
                    reply(incoming, "400 Bad Request", "Invalid authorization callback."); return@use
                }
                if (callback.getQueryParameter("error") != null) { reply(incoming, "200 OK", "Sign-in cancelled. Return to Reka."); finish(null, "ChatGPT permission was declined."); return }
                val issued = callback.getQueryParameter("client_id") ?: if (client != "dynamic_agent_client") client else ""
                val code = callback.getQueryParameter("code") ?: ""
                if (issued.isEmpty() || issued == "dynamic_agent_client" || (client != "dynamic_agent_client" && issued != client) || code.isEmpty()) throw IllegalArgumentException()
                val tokens = exchange(issued, code, verifier, redirect)
                reply(incoming, "200 OK", "<h2>ChatGPT sign-in complete</h2><p>Return to Reka to finish connecting your VM.</p><a href=\"in.aleemk.reka://chatgpt/complete\">Return to Reka</a>")
                finish(tokens); return
            }
        }
        finish(null, "Sign-in timed out. Please reconnect.")
    }
    private fun exchange(client: String, code: String, verifier: String, redirect: String): Map<String, Any?> {
        val values = mapOf("grant_type" to "authorization_code", "client_id" to client, "code" to code,
            "code_verifier" to verifier, "redirect_uri" to redirect, "resource" to "https://api.openai.com/v1")
        val form = values.entries.joinToString("&") { URLEncoder.encode(it.key, "UTF-8") + "=" + URLEncoder.encode(it.value, "UTF-8") }
        val connection = URL("https://auth.openai.com/api/accounts/oauth/token").openConnection() as HttpURLConnection
        try {
            connection.connectTimeout = 15000; connection.readTimeout = 30000; connection.requestMethod = "POST"
            connection.instanceFollowRedirects = false; connection.doOutput = true
            connection.setRequestProperty("Content-Type", "application/x-www-form-urlencoded")
            connection.outputStream.use { it.write(form.toByteArray(Charsets.UTF_8)) }
            if (connection.responseCode != 200) throw IllegalStateException()
            val text = connection.inputStream.use { input ->
                val out = ByteArrayOutputStream(); val buffer = ByteArray(8192)
                while (out.size() <= 1_048_576) { val n = input.read(buffer); if (n < 0) break; out.write(buffer, 0, n) }
                out.toString("UTF-8")
            }
            if (text.length > 1_048_576) throw IllegalStateException()
            val json = JSONObject(text)
            val result = mutableMapOf<String, Any?>("client_id" to client)
            for (key in listOf("access_token", "refresh_token", "id_token", "scope")) result[key] = json.getString(key)
            result["expires_in"] = json.getLong("expires_in")
            return result
        } finally { connection.disconnect() }
    }
    private fun reply(socket: Socket, status: String, body: String) {
        val html = "<!doctype html><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>Reka</title>$body"
        val bytes = html.toByteArray(Charsets.UTF_8)
        socket.getOutputStream().write(("HTTP/1.1 $status\r\nContent-Type: text/html; charset=utf-8\r\nCache-Control: no-store\r\nContent-Security-Policy: default-src 'none'; style-src 'unsafe-inline'\r\nContent-Length: ${bytes.size}\r\nConnection: close\r\n\r\n").toByteArray(Charsets.US_ASCII) + bytes)
    }
    override fun onDestroy() { listener?.close(); executor.shutdownNow(); finish(null, "Connection ended. Please reconnect if needed."); super.onDestroy() }
}
