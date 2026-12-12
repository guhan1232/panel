// AppUpdate.kt —— APP 自更新中心（无需面板登录态）：
// ① AppUpdater：优先读取 CNB Release 公开元数据（raw/app-release/VERSION.json → raw/azapp/VERSION.json），
//    与 BuildConfig.VERSION_NAME 比对；APK 直链公开可下载，无需任何面板会话。
// ② startAppUpdate：OkHttp 流式下载 + SHA256 校验（可选）+ FileProvider 拉起安装（从 MeScreens 迁出共享）。
// ③ AppUpdateBanner：银行风「发现新版本」横幅卡（红主按钮 + 下载进度）。
package cn.clupanel.panel.ui

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.SystemUpdate
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import cn.clupanel.panel.data.Api
import cn.clupanel.panel.data.BuildVersion
import cn.clupanel.panel.data.Http
import cn.clupanel.panel.data.UpdateInfo
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import java.security.MessageDigest

// ---- 版本元数据（CNB 公开源）----

private const val REPO_RAW_BASE = "https://cnb.cool/hanyuxin/panel/-/raw"
private const val REPO_ASSET_BASE = "https://cnb.cool/hanyuxin/panel/-/releases/download/app-release"

@Serializable
private data class RemoteVer(val latest_version: String = "", val release_notes: String = "", val sha256: String = "")

/** 版本比较：a > b 返回 1，a < b 返回 -1，相等返回 0。按数值段逐段比较（1.10.0 > 1.9.9）。 */
fun compareVersions(a: String, b: String): Int {
    val pa = a.trim().removePrefix("v").split('.').map { it.toIntOrNull() ?: 0 }
    val pb = b.trim().removePrefix("v").split('.').map { it.toIntOrNull() ?: 0 }
    for (i in 0 until maxOf(pa.size, pb.size)) {
        val x = pa.getOrElse(i) { 0 }
        val y = pb.getOrElse(i) { 0 }
        if (x != y) return if (x > y) 1 else -1
    }
    return 0
}

/** 免登录更新检查器：CNB Release 公开源（raw 元数据 + 公开 APK 直链），不依赖任何面板会话。 */
object AppUpdater {

    /**
     * 检查最新版本（无需登录）：
     * 依次尝试 Release 附件 VERSION.json（构建时生成，含 sha256）→ raw/app-release/VERSION.json（tag 指向最新构建 commit）
     * → raw/azapp/VERSION.json（分支兜底）。任一成功即返回 UpdateInfo（apk_url 为公开直链）；全部失败返回无更新占位。
     */
    suspend fun checkPublic(): UpdateInfo {
        val cur = BuildVersion.CURRENT
        val sources = listOf(
            "$REPO_ASSET_BASE/VERSION.json",
            "$REPO_RAW_BASE/app-release/VERSION.json",
            "$REPO_RAW_BASE/azapp/VERSION.json",
        )
        for (url in sources) {
            try {
                val body = withContext(Dispatchers.IO) {
                    updateHttp.newCall(okhttp3.Request.Builder().url(url).build()).execute().use { r ->
                        if (!r.isSuccessful) throw java.io.IOException("HTTP " + r.code)
                        r.body?.string() ?: ""
                    }
                }
                val v = Http.json.decodeFromString<RemoteVer>(body)
                val latest = v.latest_version.trim().removePrefix("v")
                if (latest.isNotBlank()) {
                    return UpdateInfo(
                        has_update = compareVersions(latest, cur) > 0,
                        current = cur,
                        latest = latest,
                        apk_url = "$REPO_ASSET_BASE/clupanel-panel-$latest.apk",
                        notes = v.release_notes,
                        sha256 = v.sha256,
                    )
                }
            } catch (_: Exception) {
                // 换下一个源
            }
        }
        return UpdateInfo(current = cur)
    }
}

// ---- 下载与安装（原 MeScreens 私有实现，迁出共享）----

/** 流式计算 SHA256（更新包完整性校验）。 */
fun sha256Of(input: java.io.InputStream): String {
    val md = MessageDigest.getInstance("SHA-256")
    val buf = ByteArray(8192)
    var n: Int
    while (input.read(buf).also { n = it } > 0) md.update(buf, 0, n)
    return md.digest().joinToString("") { "%02x".format(it) }
}

private val APK_MIME = "application/vnd.android.package-archive"

private val updateHttp by lazy {
    okhttp3.OkHttpClient.Builder()
        .connectTimeout(30, java.util.concurrent.TimeUnit.SECONDS)
        .readTimeout(120, java.util.concurrent.TimeUnit.SECONDS)
        .followRedirects(true)
        .build()
}

/** 流式下载 APK →（可选）SHA256 校验 → FileProvider 拉起系统安装器。onProgress：-1 未开始 / 0-99 下载中 / 100 校验中。 */
fun startAppUpdate(
    ctx: android.content.Context, url: String, ver: String, expectSha: String,
    onProgress: (Int) -> Unit, onDone: (Boolean) -> Unit,
) {
    try {
        val dir = ctx.getExternalFilesDir("updates") ?: ctx.cacheDir
        val f = java.io.File(dir, "clupanel-panel-update.apk")
        f.parentFile?.mkdirs()
        if (f.exists() && f.length() > 0) f.delete()
        val resp = updateHttp.newCall(okhttp3.Request.Builder().url(url).build()).execute()
        resp.use { r ->
            if (!r.isSuccessful) throw java.io.IOException("HTTP " + r.code)
            val body = r.body ?: throw java.io.IOException("空响应")
            val total = body.contentLength()
            f.outputStream().use { out ->
                body.byteStream().use { ins ->
                    val buf = ByteArray(8192)
                    var n: Int
                    var done = 0L
                    while (ins.read(buf).also { n = it } > 0) {
                        out.write(buf, 0, n)
                        done += n
                        if (total > 0) onProgress(((done * 100) / total).toInt().coerceIn(0, 99))
                    }
                }
            }
        }
        onProgress(100)
        val got = f.inputStream().use { sha256Of(it) }
        if (expectSha.isBlank() || got.equals(expectSha, ignoreCase = true)) {
            val uri = androidx.core.content.FileProvider.getUriForFile(ctx, ctx.packageName + ".fileprovider", f)
            ctx.startActivity(android.content.Intent(android.content.Intent.ACTION_VIEW).apply {
                setDataAndType(uri, APK_MIME)
                addFlags(android.content.Intent.FLAG_GRANT_READ_URI_PERMISSION or android.content.Intent.FLAG_ACTIVITY_NEW_TASK)
            })
            onDone(true)
        } else {
            f.delete()
            android.widget.Toast.makeText(ctx, "更新包校验失败（SHA256 不符），已取消安装", android.widget.Toast.LENGTH_SHORT).show()
            onDone(false)
        }
    } catch (e: Exception) {
        android.widget.Toast.makeText(ctx, "下载失败：" + (e.message ?: "未知错误"), android.widget.Toast.LENGTH_SHORT).show()
        onDone(false)
    }
}

// ---- 银行风「发现新版本」横幅卡 ----

/** 金融 APP 式更新横幅：红图标 + 版本对比 + 更新说明 + 红色主按钮「立即更新」+ 下载进度。 */
@Composable
fun AppUpdateBanner(info: UpdateInfo) {
    if (!info.has_update || info.apk_url.isBlank()) return
    val ctx = LocalContext.current
    val scope = rememberCoroutineScope()
    var progress by remember { mutableIntStateOf(-1) }

    BankCard {
        Column(Modifier.fillMaxWidth().padding(14.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Icon(Icons.Outlined.SystemUpdate, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(20.dp))
                Spacer(Modifier.width(8.dp))
                Text("发现新版本 v${info.latest}", fontSize = 15.sp, fontWeight = FontWeight.Bold, color = MaterialTheme.colorScheme.onSurface)
                Spacer(Modifier.weight(1f))
                Text("当前 v${info.current}", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            if (info.notes.isNotBlank()) {
                Spacer(Modifier.height(6.dp))
                Text(info.notes, fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 2)
            }
            Spacer(Modifier.height(10.dp))
            when {
                progress in 0..99 -> {
                    LinearProgressIndicator(progress = progress / 100f, modifier = Modifier.fillMaxWidth().height(5.dp))
                    Spacer(Modifier.height(5.dp))
                    Text("正在下载更新包… $progress%", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                progress == 100 -> Text("校验完整性…", fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                else -> Button(
                    onClick = {
                        scope.launch(Dispatchers.IO) {
                            startAppUpdate(ctx, info.apk_url, info.latest, info.sha256, { p -> progress = p }, { progress = -1 })
                        }
                    },
                    modifier = Modifier.fillMaxWidth().height(42.dp),
                    shape = androidx.compose.foundation.shape.RoundedCornerShape(21.dp),
                    colors = BankPrimaryButtonColors(),
                ) {
                    Text("立即更新", fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
                }
            }
        }
    }
}
