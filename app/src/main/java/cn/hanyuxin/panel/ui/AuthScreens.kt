// AuthScreens.kt —— 服务器列表、手动添加、扫码、登录、扫码授权确认（docs/APP.md §5/§6.1）。
package cn.hanyuxin.panel.ui

import android.Manifest
import android.content.pm.PackageManager
import android.os.Build
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.camera.core.CameraSelector
import androidx.camera.core.ImageAnalysis
import androidx.camera.core.ImageProxy
import androidx.camera.core.Preview
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.view.PreviewView
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.Fingerprint
import androidx.compose.material.icons.outlined.SystemUpdate
import androidx.compose.material.icons.outlined.Key
import androidx.compose.material.icons.outlined.Lock
import androidx.compose.material.icons.outlined.Notifications
import androidx.compose.material.icons.outlined.QrCodeScanner
import androidx.compose.material.icons.outlined.Shield
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalLifecycleOwner
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.sp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.ContextCompat
import cn.hanyuxin.panel.data.Api
import cn.hanyuxin.panel.data.ApiException
import cn.hanyuxin.panel.data.QrData
import cn.hanyuxin.panel.data.ServerInfo
import cn.hanyuxin.panel.data.ServerStore
import cn.hanyuxin.panel.data.UnauthorizedException
import cn.hanyuxin.panel.data.UpdateInfo
import cn.hanyuxin.panel.data.clientFor
import com.google.zxing.BarcodeFormat
import com.google.zxing.BinaryBitmap
import com.google.zxing.DecodeHintType
import com.google.zxing.MultiFormatReader
import com.google.zxing.PlanarYUVLuminanceSource
import com.google.zxing.common.HybridBinarizer
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.suspendCancellableCoroutine
import java.util.concurrent.Executors
import kotlin.coroutines.resume

// ---- 服务器卡包（登录前首页，银行 APP 卡包形态）----

@Composable
fun ServersScreen(onEnter: (ServerInfo) -> Unit, onAdd: () -> Unit, onScan: () -> Unit) {
    val servers by ServerStore.servers.collectAsState()
    val scope = androidx.compose.runtime.rememberCoroutineScope()
    var deleting by remember { mutableStateOf<ServerInfo?>(null) }
    // 未登录可管理：重命名服务器卡昵称（本地态）
    var renaming by remember { mutableStateOf<ServerInfo?>(null) }
    // 未登录可管理：生物识别锁开关（本地态，无需面板会话）
    var bioLock by remember { mutableStateOf(ServerStore.bioEnabled()) }
    // 免登录自更新：进首页即从 CNB 公开源检查，无需任何面板会话
    var update by remember { mutableStateOf<UpdateInfo?>(null) }
    var checkingUpdate by remember { mutableStateOf(false) }
    val ctx = androidx.compose.ui.platform.LocalContext.current
    LaunchedEffect(Unit) { update = AppUpdater.checkPublic() }

    Column(Modifier.fillMaxSize().background(MaterialTheme.colorScheme.background)) {
        // 青绿渐变 Hero：品牌行 + 卡包标题
        Box(
            Modifier
                .fillMaxWidth()
                .background(HeroBrush, RoundedCornerShape(bottomStart = 26.dp, bottomEnd = 26.dp))
                .statusBarsPadding()
                .padding(start = 20.dp, end = 20.dp, top = 16.dp, bottom = 24.dp),
        ) {
            Column {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Box(
                        Modifier
                            .size(34.dp)
                            .background(Color.White.copy(alpha = 0.20f), RoundedCornerShape(10.dp)),
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(Icons.Outlined.Dns, null, tint = Color.White, modifier = Modifier.size(19.dp))
                    }
                    Spacer(Modifier.width(9.dp))
                    Text("寒语馨面板", color = Color.White, fontSize = 14.sp, fontWeight = FontWeight.Bold, modifier = Modifier.weight(1f))
                    Text(
                        "v" + cn.hanyuxin.panel.BuildConfig.VERSION_NAME,
                        color = Color.White.copy(alpha = 0.75f), fontSize = 11.sp,
                    )
                }
                Spacer(Modifier.height(20.dp))
                Text("我的服务器卡包", color = Color.White, fontSize = 22.sp, fontWeight = FontWeight.Bold)
                Spacer(Modifier.height(4.dp))
                Text(
                    if (servers.isEmpty()) "添加服务器，开始金融级管控" else "${servers.size} 台服务器 · 金融级安全管控",
                    color = Color.White.copy(alpha = 0.80f), fontSize = 12.sp,
                )
            }
        }

        LazyColumn(
            Modifier.weight(1f).fillMaxWidth(),
            contentPadding = androidx.compose.foundation.layout.PaddingValues(16.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            // ---- 快捷宫格（银行 APP 登录前快捷位）：扫码/手动/生物锁/检查更新 ----
            item("quick") {
                BankCard {
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceEvenly) {
                        BankTile(Icons.Outlined.QrCodeScanner, "扫码添加", MaterialTheme.colorScheme.primary) { onScan() }
                        BankTile(Icons.Outlined.Add, "手动添加", HeroTeal) { onAdd() }
                        BankTile(
                            Icons.Outlined.Fingerprint,
                            if (bioLock) "生物锁·开" else "生物锁·关",
                            if (bioLock) MaterialTheme.colorScheme.primary else IdleGray,
                        ) {
                            bioLock = !bioLock
                            ServerStore.setBioEnabled(bioLock)
                            android.widget.Toast.makeText(
                                ctx,
                                if (bioLock) "生物识别锁已开启" else "生物识别锁已关闭",
                                android.widget.Toast.LENGTH_SHORT,
                            ).show()
                        }
                        BankTile(
                            Icons.Outlined.SystemUpdate, "检查更新",
                            if (update?.has_update == true) MaterialTheme.colorScheme.primary else IdleGray,
                        ) {
                            scope.launch {
                                checkingUpdate = true
                                update = AppUpdater.checkPublic()
                                checkingUpdate = false
                            }
                        }
                    }
                }
            }

            // 更新横幅（免登录可用）
            update?.let { u -> if (u.has_update) item("update") { AppUpdateBanner(u) } }
            if (checkingUpdate) item("checking") { Text("正在检查更新…", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(start = 4.dp)) }

            if (servers.isEmpty()) {
                item { BankEmptyView("卡包还是空的\n用面板 Web 登录页的「扫码登录」二维码一键添加") }
            } else {
                items(servers, key = { it.host }) { s ->
                    BankServerCard(
                        server = s,
                        onEnter = { onEnter(s) },
                        onDelete = { deleting = s },
                        onRename = { renaming = s },
                    )
                }
            }
        }
    }
    deleting?.let { s ->
        AlertDialog(
            onDismissRequest = { deleting = null },
            title = { Text("删除服务器") },
            text = { Text("将删除 ${s.host} 的本地记录与会话令牌（不影响面板本身）。") },
            confirmButton = { TextButton(onClick = { ServerStore.remove(s.host); deleting = null }) { Text("删除") } },
            dismissButton = { TextButton(onClick = { deleting = null }) { Text("取消") } },
        )
    }
    // 未登录可管理：重命名服务器卡（本地记录，不影响面板）
    renaming?.let { s ->
        var newName by remember(s.host) { mutableStateOf(s.name) }
        AlertDialog(
            onDismissRequest = { renaming = null },
            title = { Text("重命名服务器") },
            text = {
                Column {
                    KeyValue("地址", s.host, mono = true)
                    Spacer(Modifier.height(6.dp))
                    OutlinedTextField(newName, { newName = it }, label = { Text("备注名") }, singleLine = true)
                }
            },
            confirmButton = {
                TextButton(onClick = {
                    ServerStore.upsert(s.host, s.entrance, newName.trim())
                    renaming = null
                }) { Text("保存") }
            },
            dismissButton = { TextButton(onClick = { renaming = null }) { Text("取消") } },
        )
    }
}

/** 银行卡式服务器卡：青绿渐变卡面 + 卡号式地址 + 状态徽标，点击进入。 */
@Composable
private fun BankServerCard(server: ServerInfo, onEnter: () -> Unit, onDelete: () -> Unit, onRename: () -> Unit) {
    val loggedIn = ServerStore.token(server.host) != null
    Box(
        Modifier
            .fillMaxWidth()
            .height(118.dp)
            .clip(RoundedCornerShape(18.dp))
            .background(BankHeroBrush)
            .clickable(onClick = onEnter)
            .padding(16.dp),
    ) {
        // 右上：状态徽标
        Text(
            if (loggedIn) "已登录" else "未登录 · 点击后登录",
            fontSize = 10.sp,
            fontWeight = FontWeight.Medium,
            color = Color.White,
            modifier = Modifier
                .align(Alignment.TopEnd)
                .background(
                    if (loggedIn) Color.White.copy(alpha = 0.22f) else Color.White.copy(alpha = 0.12f),
                    RoundedCornerShape(7.dp),
                )
                .padding(horizontal = 8.dp, vertical = 3.dp),
        )
        // 左上：卡名 + 品牌徽标
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.align(Alignment.TopStart)) {
            Box(
                Modifier
                    .size(30.dp)
                    .background(Color.White.copy(alpha = 0.20f), RoundedCornerShape(9.dp)),
                contentAlignment = Alignment.Center,
            ) {
                Icon(Icons.Outlined.Dns, null, tint = Color.White, modifier = Modifier.size(17.dp))
            }
            Spacer(Modifier.width(9.dp))
            Text(
                server.name.ifBlank { "面板服务器" },
                color = Color.White, fontSize = 15.sp, fontWeight = FontWeight.Bold,
                maxLines = 1,
            )
        }
        // 中部：卡号式地址（等宽 + 字距）
        Text(
            server.host.removePrefix("https://").removePrefix("http://"),
            color = Color.White.copy(alpha = 0.88f),
            fontSize = 13.sp,
            fontFamily = FontFamily.Monospace,
            letterSpacing = 1.2.sp,
            modifier = Modifier.align(Alignment.CenterStart),
        )
        // 底部：提示 + 更多菜单
        Text(
            "金融级管控 · 点击进入",
            color = Color.White.copy(alpha = 0.65f), fontSize = 11.sp,
            modifier = Modifier.align(Alignment.BottomStart),
        )
        var menu by remember { mutableStateOf(false) }
        Box(Modifier.align(Alignment.BottomEnd)) {
            Icon(
                Icons.Filled.MoreVert, "更多",
                Modifier
                    .clip(RoundedCornerShape(8.dp))
                    .clickable { menu = true },
                tint = Color.White.copy(alpha = 0.85f),
            )
            DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                DropdownMenuItem(text = { Text("重命名") }, leadingIcon = { Icon(Icons.Outlined.Edit, null) }, onClick = { menu = false; onRename() })
                DropdownMenuItem(text = { Text("删除") }, leadingIcon = { Icon(Icons.Outlined.Delete, null) }, onClick = { menu = false; onDelete() })
            }
        }
    }
}

// ---- 手动添加 ----

@Composable
fun AddServerScreen(onDone: () -> Unit) {
    var host by remember { mutableStateOf("") }
    var entrance by remember { mutableStateOf("") }
    var name by remember { mutableStateOf("") }
    var err by remember { mutableStateOf<String?>(null) }

    BankAuthPage("手动添加服务器", "面板地址形如 https://IP:端口；入口码见安装完成提示或 Web 登录页地址 /s/<入口码>") {
        OutlinedTextField(host, { host = it }, label = { Text("面板地址") }, placeholder = { Text("https://IP:端口，如 https://1.2.3.4:27958") }, modifier = Modifier.fillMaxWidth(), singleLine = true,
            // L7：明文 HTTP 提示加密风险
            supportingText = {
                if (host.trim().startsWith("http://")) {
                    Text("明文 HTTP：登录凭据不加密，建议 HTTPS", fontSize = 12.sp, color = WarnAmber)
                }
            })
        OutlinedTextField(entrance, { entrance = it }, label = { Text("安全入口码") }, modifier = Modifier.fillMaxWidth(), singleLine = true)
        OutlinedTextField(name, { name = it }, label = { Text("备注名（可选）") }, modifier = Modifier.fillMaxWidth(), singleLine = true)
        ErrorBanner(err)
        Button(
            onClick = {
                val h = host.trim()
                // L7：host 形态校验（http/https + 域名或 IP + 可选端口 + 可选结尾斜杠，
                //      ServerStore.upsert 会统一去尾斜杠）
                if (!Regex("^https?://[A-Za-z0-9.\\-]+(:\\d{1,5})?/?$").matches(h)) {
                    err = "面板地址格式不正确，需形如 https://IP:端口"
                    return@Button
                }
                if (entrance.isBlank()) {
                    err = "请填写安全入口码"
                    return@Button
                }
                ServerStore.upsert(h, entrance.trim(), name.trim())
                onDone()
            },
            modifier = Modifier.fillMaxWidth(),
            colors = BankPrimaryButtonColors(),
        ) { Text("保存") }
        OutlinedButton(onClick = onDone, modifier = Modifier.fillMaxWidth()) { Text("取消") }
    }
}

// ---- 扫码（CameraX + zxing，无 GMS 依赖）----

@Composable
fun ScannerScreen(onQr: (QrData) -> Unit, onClose: () -> Unit, onText: ((String) -> Unit)? = null) {
    val ctx = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    var hasPermission by remember {
        mutableStateOf(ContextCompat.checkSelfPermission(ctx, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED)
    }
    val permLauncher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted -> hasPermission = granted }
    LaunchedEffect(Unit) { if (!hasPermission) permLauncher.launch(Manifest.permission.CAMERA) }

    val previewView = remember { PreviewView(ctx) }
    val analyzerExecutor = remember { Executors.newSingleThreadExecutor() }
    // N22：记录已绑定的 provider，离开扫码页时解绑相机（旧实现仅关闭分析线程，
    // 相机绑定在 Activity 生命周期上持续打开）
    val cameraProviderRef = remember { mutableStateOf<androidx.camera.lifecycle.ProcessCameraProvider?>(null) }
    DisposableEffect(Unit) {
        onDispose {
            // L2：先解绑相机（停止投递分析帧）再关线程池，避免向已 shutdown 的 executor 投递任务
            cameraProviderRef.value?.unbindAll()
            analyzerExecutor.shutdown()
        }
    }

    Box(Modifier.fillMaxSize()) {
        if (hasPermission) {
            AndroidView(factory = { previewView }, modifier = Modifier.fillMaxSize())
            LaunchedEffect(Unit) {
                val provider = suspendCancellableCoroutine { cont ->
                    val fut = ProcessCameraProvider.getInstance(ctx)
                    fut.addListener({ cont.resume(fut.get()) }, ContextCompat.getMainExecutor(ctx))
                }
                // L4：provider 就绪前页面可能已退出（协程已取消）——取消则不再绑定相机
                ensureActive()
                cameraProviderRef.value = provider
                val preview = Preview.Builder().build().also { it.setSurfaceProvider(previewView.surfaceProvider) }
                val reader = MultiFormatReader().apply {
                    setHints(
                        mapOf(
                            DecodeHintType.POSSIBLE_FORMATS to listOf(BarcodeFormat.QR_CODE),
                            DecodeHintType.TRY_HARDER to true,
                        ),
                    )
                }
                val analysis = ImageAnalysis.Builder()
                    .setTargetResolution(android.util.Size(1280, 720))
                    .setBackpressureStrategy(ImageAnalysis.STRATEGY_KEEP_ONLY_LATEST)
                    .build()
                // L1：扫码结果改为分析闭包内局部 var（单线程 executor 独占访问），
                // 不在分析线程读写 Compose snapshot 状态；onQr 仍切回主线程回调
                var result: QrData? = null
                analysis.setAnalyzer(analyzerExecutor) { proxy ->
                    if (result == null) {
                        decodeFrame(reader, proxy)?.let { text ->
                            QrData.parse(text)?.let { qr ->
                                result = qr
                                ContextCompat.getMainExecutor(ctx).execute { if (qr.isTotp && onText != null) onText(text) else onQr(qr) }
                            }
                        }
                    }
                    proxy.close()
                }
                provider.unbindAll()
                val camera = provider.bindToLifecycle(lifecycleOwner, CameraSelector.DEFAULT_BACK_CAMERA, preview, analysis)
                // 拍屏幕二维码需要近距离对焦：对取景中心持续自动对焦（disableAutoCancel = 不自动解除）
                camera.cameraControl.startFocusAndMetering(
                    androidx.camera.core.FocusMeteringAction.Builder(
                        androidx.camera.core.SurfaceOrientedMeteringPointFactory(1f, 1f).createPoint(0.5f, 0.5f),
                        androidx.camera.core.FocusMeteringAction.FLAG_AF or androidx.camera.core.FocusMeteringAction.FLAG_AE,
                    ).disableAutoCancel().build()
                )
            }
        } else {
            Column(Modifier.fillMaxSize().padding(24.dp), verticalArrangement = Arrangement.Center, horizontalAlignment = Alignment.CenterHorizontally) {
                Text("需要相机权限才能扫码", color = MaterialTheme.colorScheme.onSurfaceVariant)
                Spacer(Modifier.height(12.dp))
                Button(onClick = { permLauncher.launch(Manifest.permission.CAMERA) }) { Text("授权相机") }
            }
        }
        Row(Modifier.align(Alignment.TopStart).padding(8.dp)) {
            OutlinedButton(onClick = onClose) { Text("关闭") }
        }
        Text(
            "将二维码对准取景框 · 保持 10–30cm · 光线充足更易识别",
            color = androidx.compose.ui.graphics.Color.White,
            fontSize = 13.sp,
            modifier = Modifier.align(Alignment.BottomCenter).padding(bottom = 28.dp)
                .background(androidx.compose.ui.graphics.Color.Black.copy(alpha = 0.55f), RoundedCornerShape(8.dp))
                .padding(horizontal = 14.dp, vertical = 8.dp),
        )
    }
}

/** YUV → 亮度平面 → zxing 解码，尝试四个旋转角（竖屏 QR 兼容）。 */
private fun decodeFrame(reader: MultiFormatReader, image: ImageProxy): String? {
    return try {
        val plane = image.planes[0]
        val buf = plane.buffer
        val w = image.width
        val h = image.height
        val rowStride = plane.rowStride
        val pixelStride = plane.pixelStride
        val data = ByteArray(w * h)
        if (pixelStride == 1 && rowStride == w) {
            buf.get(data)
        } else {
            var pos = 0
            for (row in 0 until h) {
                buf.position(row * rowStride)
                if (pixelStride == 1) {
                    buf.get(data, pos, w)
                } else {
                    for (col in 0 until w) data[pos + col] = buf.get(row * rowStride + col * pixelStride)
                }
                pos += w
            }
        }
        buf.rewind()
        var bitmap = BinaryBitmap(HybridBinarizer(PlanarYUVLuminanceSource(data, w, h, 0, 0, w, h, false)))
        repeat(4) {
            try {
                return reader.decode(bitmap)?.text
            } catch (_: Exception) {
                bitmap = bitmap.rotateCounterClockwise()
            }
        }
        null
    } catch (_: Exception) {
        null
    } finally {
        reader.reset()
    }
}

// ---- 登录（账密 + 2FA；带 qrKey 时登录后自动为浏览器授权）----

@Composable
fun LoginScreen(server: ServerInfo, qrKey: String, onLoggedIn: (ServerInfo) -> Unit, onClose: () -> Unit) {
    val scope = rememberCoroutineScope()
    var user by remember { mutableStateOf("") }
    var pass by remember { mutableStateOf("") }
    var code by remember { mutableStateOf("") }
    var need2fa by remember { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }
    var err by remember { mutableStateOf<String?>(null) }
    var status by remember { mutableStateOf<String?>(null) }

    BankAuthPage(
        title = "登录 ${server.name.ifBlank { server.host }}",
        subtitle = "入口码 ${server.entrance}",
    ) {
        OutlinedTextField(user, { user = it }, label = { Text("用户名") }, modifier = Modifier.fillMaxWidth(), singleLine = true)
        OutlinedTextField(
            pass, { pass = it },
            label = { Text("密码") },
            modifier = Modifier.fillMaxWidth(),
            singleLine = true,
            visualTransformation = PasswordVisualTransformation(),
        )
        if (need2fa) {
            OutlinedTextField(code, { code = it }, label = { Text("两因素验证码（6 位）") }, modifier = Modifier.fillMaxWidth(), singleLine = true,
                // 2FA 为纯数字：数字密码键盘 + 完成键
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.NumberPassword, imeAction = ImeAction.Done))
        }
        ErrorBanner(err)
        status?.let { Text(it, color = MaterialTheme.colorScheme.primary, fontSize = 13.sp) }
        Button(
            onClick = {
                if (user.isBlank() || pass.isBlank() || (need2fa && code.isBlank())) {
                    err = "请完整填写登录信息"
                    return@Button
                }
                busy = true; err = null
                scope.launch {
                    try {
                        val device = "${Build.MANUFACTURER} ${Build.MODEL}".trim()
                        // APP 即验证器：本机已绑定 2FA 时自动填充当前动态码（无感两因素）
                        val autoCode = if (code.isBlank() && ServerStore.totpSecret().isNotBlank()) {
                            TotpCalculator.currentCode(ServerStore.totpSecret())
                        } else code
                        val resp = Api.login(server, user.trim(), pass, autoCode, device)
                        if (resp.need_2fa) {
                            need2fa = true
                            err = "该账号已启用两因素验证，请输入验证码"
                        } else {
                            if (qrKey.isNotBlank()) {
                                status = "登录成功，正在为浏览器授权…"
                                val c = clientFor(ServerStore.byHost(server.host) ?: server)
                                // M2：自动授权失败不再静默吞掉——apiGuard 包裹，失败原因透出给用户
                                var authErr: String? = null
                                val confirmed =
                                    apiGuard(onError = { e -> authErr = e.message ?: "授权失败" }) { Api.qrConfirm(c, qrKey) } != null &&
                                    apiGuard(onError = { e -> authErr = e.message ?: "授权失败" }) { Api.qrApprove(c, qrKey) } != null
                                if (confirmed) {
                                    status = "已确认，浏览器将自动登录"
                                    kotlinx.coroutines.delay(800)
                                } else {
                                    status = "登录成功，但为浏览器授权失败：${authErr ?: "会话已失效"}；请在 Web 端重新扫码"
                                    // 仅登录不授权：停留片刻让用户读到提示，再正常进入面板
                                    kotlinx.coroutines.delay(3000)
                                }
                            }
                            onLoggedIn(ServerStore.byHost(server.host) ?: server)
                            onClose()
                        }
                    } catch (e: ApiException) {
                        err = e.message
                    } catch (e: UnauthorizedException) {
                        // 自动填充的动态码被拒（本机绑定的 secret 已过期/与服务器不一致）：
                        // 清掉本地旧 secret，强制弹出验证码输入框让用户手动输入，避免永久循环
                        if (code.isBlank() && ServerStore.totpSecret().isNotBlank()) {
                            ServerStore.setTotpSecret("")
                            need2fa = true
                            err = "本机动态码校验失败（绑定可能已更新），请手动输入验证码"
                        } else {
                            err = e.message
                        }
                    } catch (e: Exception) {
                        err = (e::class.simpleName ?: "Error") + ": " + (e.message ?: "无详情")
                    } finally {
                        busy = false
                    }
                }
            },
            enabled = !busy,
            modifier = Modifier.fillMaxWidth(),
        ) {
            if (busy) CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp) else Text("登录")
        }
        OutlinedButton(onClick = onClose, modifier = Modifier.fillMaxWidth()) { Text("取消") }
    }
}

// ---- 扫码授权确认（已登录服务器）----

@Composable
fun QrApproveScreen(server: ServerInfo, key: String, onDone: () -> Unit) {
    val toastCtx = LocalContext.current
    val scope = rememberCoroutineScope()
    var busy by remember { mutableStateOf(false) }
    var err by remember { mutableStateOf<String?>(null) }

    Column(Modifier.fillMaxSize().padding(24.dp), verticalArrangement = Arrangement.Center, horizontalAlignment = Alignment.CenterHorizontally) {
        BankCard {
            Column(Modifier.padding(24.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                Icon(Icons.Outlined.Shield, null, Modifier.size(44.dp), tint = MaterialTheme.colorScheme.primary)
                Spacer(Modifier.height(12.dp))
                Text("确认在浏览器登录？", style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
                Spacer(Modifier.height(6.dp))
                Text("服务器", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                Text(server.host, fontFamily = FontFamily.Monospace, fontSize = 14.sp)
                Spacer(Modifier.height(8.dp))
                Text("确认后，扫过该二维码的浏览器将免密登录该面板。请核对服务器地址无误。", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                Spacer(Modifier.height(16.dp))
                ErrorBanner(err)
                if (busy) {
                    CircularProgressIndicator()
                } else {
                    Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        OutlinedButton(onClick = onDone) { Text("取消") }
                        Button(onClick = {
                            busy = true; err = null
                            scope.launch {
                                try {
                                    val c = clientFor(server)
                                    Api.qrConfirm(c, key)
                                    Api.qrApprove(c, key)
                                    android.widget.Toast.makeText(toastCtx, "已在浏览器完成登录", android.widget.Toast.LENGTH_SHORT).show()
                                    onDone()
                                } catch (e: Exception) {
                                    err = e.message ?: "授权失败"
                                } finally {
                                    busy = false
                                }
                            }
                        }) { Text("确认登录") }
                    }
                }
            }
        }
    }
}
