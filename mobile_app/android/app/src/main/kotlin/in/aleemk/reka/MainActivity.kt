package `in`.aleemk.reka

import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel

class MainActivity : FlutterActivity() {
    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "reka/chatgpt").setMethodCallHandler { call, result ->
            when (call.method) {
                "signIn" -> ChatGPTAuthService.start(this, call.arguments as? Map<*, *> ?: emptyMap<Any, Any>(), result)
                else -> result.notImplemented()
            }
        }
    }
}
