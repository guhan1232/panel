// FilesScreen.kt —— 文件管理：浏览、mkdir/重命名/删除、上传下载、文本编辑（docs/APP.md §6.5）。
package cn.hanyuxin.panel.ui

import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.outlined.CreateNewFolder
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.CloudUpload
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import cn.hanyuxin.panel.data.Api
import cn.hanyuxin.panel.data.FileEntry
import cn.hanyuxin.panel.data.ServerInfo
import cn.hanyuxin.panel.data.clientFor
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.time.OffsetDateTime
import java.time.format.DateTimeFormatter

@Composable
fun FilesScreen(server: ServerInfo) {
    val ctx = LocalContext.current
    val scope = rememberCoroutineScope()
    var path by remember(server.host) { mutableStateOf("/") }
    var listing by remember(path) { mutableStateOf<cn.hanyuxin.panel.data.FileList?>(null) }
    var err by remember { mutableStateOf<String?>(null) }
    var reload by remember { mutableStateOf(0) }
    var busy by remember { mutableStateOf(false) }
    var dlgMkdir by remember { mutableStateOf(false) }
    var dlgRename by remember { mutableStateOf<FileEntry?>(null) }
    var dlgDelete by remember { mutableStateOf<FileEntry?>(null) }
    var menuFor by remember { mutableStateOf<FileEntry?>(null) }
    var uploading by remember { mutableStateOf(false) }
    var downloading by remember { mutableStateOf<String?>(null) }
    var notice by remember { mutableStateOf<Notice?>(null) }
    // 待确认覆盖的上传 (uri, 原文件名)：当前目录已含同名项时先弹确认再传
    var uploadConfirm by remember { mutableStateOf<Pair<android.net.Uri, String>?>(null) }

    LaunchedEffect(server.host, path, reload) {
        apiGuard(onError = { err = it.message }) { Api.listFiles(clientFor(server), path) }?.let { listing = it; err = null }
    }

    // GetContent 的 uri 常是 image:42 这类无真实文件名的地址：先用 ContentResolver 查
    // OpenableColumns.DISPLAY_NAME（原文件名），查不到再回退 uri.lastPathSegment 截尾段。
    fun resolveUploadName(uri: android.net.Uri): String {
        val viaResolver = runCatching {
            ctx.contentResolver.query(uri, arrayOf(android.provider.OpenableColumns.DISPLAY_NAME), null, null, null)?.use { c ->
                if (c.moveToFirst()) c.getString(c.getColumnIndexOrThrow(android.provider.OpenableColumns.DISPLAY_NAME)) else null
            }
        }.getOrNull()?.takeIf { it.isNotBlank() }
        val raw = viaResolver ?: uri.lastPathSegment?.substringAfterLast('/')
        return raw?.takeIf { it.isNotBlank() } ?: "file"
    }

    fun doUpload(uri: android.net.Uri, name: String) {
        scope.launch {
            uploading = true
            var tmp: java.io.File? = null
            try {
                // 拷贝缓存 + 上传整体走 apiGuard：401 回登录，成功/失败路径都清理临时文件
                val ok = apiGuard(onError = { notice = Notice("上传失败：${it.message}", isError = true) }) {
                    val f = withContext(Dispatchers.IO) {
                        // 缓存临时文件保留原文件名；目录按时间戳隔离，避免并发上传重名互踩
                        val dir = java.io.File(ctx.cacheDir, "up-" + System.currentTimeMillis())
                        dir.mkdirs()
                        val out = java.io.File(dir, name)
                        tmp = out // 先登记再拷贝：拷贝中断也能在 finally 清理
                        ctx.contentResolver.openInputStream(uri)!!.use { input -> out.outputStream().use { input.copyTo(it) } }
                        out
                    }
                    // 显式传 filename：multipart 落盘名用原文件名（签名 uploadFile(c, dir, file, filename=...)）
                    Api.uploadFile(clientFor(server), path, f, filename = name)
                }
                if (ok != null) { err = null; reload++; notice = Notice("已上传 $name") }
            } finally {
                uploading = false
                // 成功/失败（含 catch 等价路径）都清理缓存临时文件及其隔离目录
                runCatching { tmp?.parentFile?.deleteRecursively() }
            }
        }
    }

    val uploadLauncher = rememberLauncherForActivityResult(ActivityResultContracts.GetContent()) { uri ->
        if (uri == null) return@rememberLauncherForActivityResult
        val name = resolveUploadName(uri)
        // 上传目标目录已含同名项时先弹覆盖确认（列出文件名+大小）
        if (listing?.items?.any { it.name == name } == true) uploadConfirm = uri to name
        else doUpload(uri, name)
    }

    var downloadTarget by remember { mutableStateOf<FileEntry?>(null) }
    val downloadLauncher = rememberLauncherForActivityResult(ActivityResultContracts.CreateDocument("application/octet-stream")) { uri ->
        val entry = downloadTarget
        if (uri == null || entry == null) return@rememberLauncherForActivityResult
        downloading = entry.name
        scope.launch {
            // .use{}：下载流在成功/异常路径都关闭（原 let+close 在异常时泄漏）；apiGuard 统一处理 401 回登录
            val ok = apiGuard(onError = { notice = Notice("下载失败：${it.message}", isError = true) }) {
                withContext(Dispatchers.IO) {
                    ctx.contentResolver.openOutputStream(uri)!!.use { out ->
                        Api.downloadFile(clientFor(server), entry.path, out)
                    }
                }
            }
            if (ok != null) { err = null; notice = Notice("已下载 ${entry.name}") }
            downloading = null
            downloadTarget = null
        }
    }

    Column(Modifier.fillMaxSize().padding(16.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            IconButton(onClick = { path = parentOf(path) }, enabled = path != "/") {
                Icon(Icons.AutoMirrored.Outlined.ArrowBack, "上级")
            }
            Text(path, fontSize = 13.sp, fontFamily = FontFamily.Monospace, modifier = Modifier.weight(1f), maxLines = 2)
            // busy/uploading/downloading 接入工具行指示器；下载中禁用上传
            if (busy || uploading || downloading != null) CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
            IconButton(onClick = { reload++ }) { Icon(Icons.Outlined.Refresh, "刷新") }
            IconButton(onClick = { dlgMkdir = true }) { Icon(Icons.Outlined.CreateNewFolder, "新建目录") }
            IconButton(onClick = { uploadLauncher.launch("*/*") }, enabled = !uploading && downloading == null) { Icon(Icons.Outlined.CloudUpload, "上传") }
        }
        Spacer(Modifier.height(8.dp))
        ErrorBanner(err)
        NoticeBar(notice, onDismiss = { notice = null })
        val l = listing
        when {
            l == null -> LoadingView()
            l.items.isEmpty() -> EmptyView("空目录")
            else -> LazyColumn(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                items(l.items, key = { it.path }) { e ->
                    ListRowCard(onClick = { if (e.is_dir) path = e.path else menuFor = e }) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Icon(
                                if (e.is_dir) Icons.Outlined.Folder else Icons.Outlined.Description, null,
                                tint = if (e.is_dir) MaterialTheme.colorScheme.secondary else MaterialTheme.colorScheme.onSurfaceVariant,
                                modifier = Modifier.size(20.dp),
                            )
                            Spacer(Modifier.width(10.dp))
                            Column(Modifier.weight(1f)) {
                                Text(e.name, fontSize = 14.sp, maxLines = 1)
                                Text(
                                    if (e.is_dir) "目录 · ${e.mode}" else "${humanSize(e.size)} · ${formatTime(e.mtime)}",
                                    fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                            if (!e.is_dir) {
                                // IconButton：自带 ≥40dp 触控目标（原裸 clickable 触控区过小）
                                IconButton(onClick = { menuFor = e }) {
                                    Icon(Icons.Outlined.MoreVert, "操作")
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    // 文件操作菜单
    menuFor?.let { e ->
        AlertDialog(
            onDismissRequest = { menuFor = null },
            title = { Text(e.name) },
            text = { Column { KeyValue("路径", e.path, mono = true); KeyValue("大小", humanSize(e.size)) } },
            confirmButton = {
                // 两行两列：窄屏/大字号不再溢出
                Column(horizontalAlignment = Alignment.End, verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                        TextButton(onClick = { menuFor = null; Router.push(Router.Route.Editor(server, e.path) { Router.pop() }) }) { Text("编辑") }
                        TextButton(onClick = { menuFor = null; downloadTarget = e; downloadLauncher.launch(e.name) }) { Text("下载") }
                    }
                    Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                        TextButton(onClick = { menuFor = null; dlgRename = e }) { Text("重命名") }
                        TextButton(onClick = { menuFor = null; dlgDelete = e }) { Text("删除", color = MaterialTheme.colorScheme.error) }
                    }
                }
            },
            dismissButton = { TextButton(onClick = { menuFor = null }) { Text("关闭") } },
        )
    }

    // 上传覆盖确认：列出文件名+大小
    uploadConfirm?.let { (uri, name) ->
        val existing = listing?.items?.firstOrNull { it.name == name }
        AlertDialog(
            onDismissRequest = { uploadConfirm = null },
            title = { Text("覆盖同名文件？") },
            text = {
                Column {
                    Text("当前目录已存在同名项，上传将覆盖：")
                    Spacer(Modifier.height(6.dp))
                    KeyValue("文件名", name, mono = true)
                    KeyValue("大小", existing?.let { humanSize(it.size) } ?: "-")
                }
            },
            confirmButton = { TextButton(onClick = { uploadConfirm = null; doUpload(uri, name) }) { Text("覆盖上传", color = MaterialTheme.colorScheme.error) } },
            dismissButton = { TextButton(onClick = { uploadConfirm = null }) { Text("取消") } },
        )
    }

    if (dlgMkdir) {
        var name by remember { mutableStateOf("") }
        AlertDialog(
            onDismissRequest = { dlgMkdir = false },
            title = { Text("新建目录") },
            text = { OutlinedTextField(name, { name = it }, label = { Text("目录名") }, singleLine = true) },
            confirmButton = {
                TextButton(onClick = {
                    if (name.isNotBlank()) scope.launch {
                        busy = true
                        try {
                            val ok = apiGuard(onError = { err = it.message ?: "创建失败" }) { Api.mkdirFile(clientFor(server), path, name.trim()) }
                            if (ok != null) { dlgMkdir = false; err = null; reload++; notice = Notice("已创建 ${name.trim()}") }
                        } finally { busy = false }
                    }
                }, enabled = !busy) { Text("创建") }
            },
            dismissButton = { TextButton(onClick = { dlgMkdir = false }) { Text("取消") } },
        )
    }

    dlgRename?.let { e ->
        var name by remember(e.path) { mutableStateOf(e.name) }
        AlertDialog(
            onDismissRequest = { dlgRename = null },
            title = { Text("重命名") },
            text = { OutlinedTextField(name, { name = it }, label = { Text("新名称") }, singleLine = true) },
            confirmButton = {
                TextButton(onClick = {
                    scope.launch {
                        busy = true
                        try {
                            val ok = apiGuard(onError = { err = it.message ?: "重命名失败" }) { Api.renameFile(clientFor(server), e.path, name.trim()) }
                            if (ok != null) { dlgRename = null; err = null; reload++; notice = Notice("已重命名") }
                        } finally { busy = false }
                    }
                }, enabled = !busy) { Text("确定") }
            },
            dismissButton = { TextButton(onClick = { dlgRename = null }) { Text("取消") } },
        )
    }

    dlgDelete?.let { e ->
        AlertDialog(
            onDismissRequest = { dlgDelete = null },
            title = { Text("删除 ${e.name}？") },
            text = { Text("将移入面板回收站（路径 ${e.path}）") },
            confirmButton = {
                TextButton(onClick = {
                    scope.launch {
                        busy = true
                        try {
                            val ok = apiGuard(onError = { err = it.message ?: "删除失败" }) { Api.deleteFiles(clientFor(server), listOf(e.path)) }
                            if (ok != null) { dlgDelete = null; err = null; reload++; notice = Notice("已删除") }
                        } finally { busy = false }
                    }
                }, enabled = !busy) { Text("删除", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { dlgDelete = null }) { Text("取消") } },
        )
    }
}

@Composable
fun EditorScreen(server: ServerInfo, path: String, onClose: () -> Unit) {
    val scope = rememberCoroutineScope()
    var content by remember(path) { mutableStateOf<String?>(null) }
    var dirty by remember(path) { mutableStateOf(false) }
    var saving by remember { mutableStateOf(false) }
    var err by remember { mutableStateOf<String?>(null) }
    var tooBig by remember(path) { mutableStateOf(false) } // >2MB：提示走 Web 端，不进入编辑
    var reload by remember(path) { mutableStateOf(0) } // 读失败重试计数
    var confirmDiscard by remember { mutableStateOf(false) } // dirty 返回确认
    var notice by remember { mutableStateOf<Notice?>(null) }

    // 返回拦截：保存中直接吞掉返回（禁用返回）；dirty 时弹「放弃修改？」确认
    BackHandler(enabled = saving || dirty || confirmDiscard) {
        if (!saving) confirmDiscard = true
    }

    fun requestClose() {
        if (saving) return
        if (dirty) confirmDiscard = true else onClose()
    }

    LaunchedEffect(path, reload) {
        val txt = apiGuard(onError = { err = it.message }) { Api.readFile(clientFor(server), path) }
        if (txt != null) {
            if (txt.length > 2_000_000) {
                tooBig = true // 不进入编辑
            } else {
                tooBig = false
                content = txt
                err = null
            }
        }
    }

    Column(Modifier.fillMaxSize().padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            IconButton(onClick = { requestClose() }, enabled = !saving) { Icon(Icons.AutoMirrored.Outlined.ArrowBack, "返回") }
            Text(path, fontSize = 12.sp, fontFamily = FontFamily.Monospace, modifier = Modifier.weight(1f), maxLines = 2)
            if (saving) CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
            else TextButton(onClick = {
                val c = content ?: return@TextButton
                saving = true
                scope.launch {
                    // 保存统一走 apiGuard：401 回登录，不再裸 runCatching
                    val ok = apiGuard(onError = { err = it.message ?: "保存失败" }) { Api.saveFile(clientFor(server), path, c) }
                    saving = false
                    if (ok != null) { dirty = false; err = null; notice = Notice("已保存") }
                }
            }) { Text(if (dirty) "保存*" else "保存") }
        }
        NoticeBar(notice, onDismiss = { notice = null })
        ErrorBanner(err)
        val c = content
        when {
            tooBig -> ErrorBanner("文件超过 2MB，请在 Web 端编辑")
            c != null -> OutlinedTextField(
                value = c,
                onValueChange = { content = it; dirty = true },
                modifier = Modifier.fillMaxSize(),
                textStyle = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace, lineHeight = 18.sp),
            )
            // 读失败态：错误条 + 重试按钮，不再永久 Loading
            err != null -> TextButton(onClick = { err = null; reload++ }) { Text("重试") }
            else -> LoadingView()
        }
    }

    if (confirmDiscard) {
        AlertDialog(
            onDismissRequest = { confirmDiscard = false },
            title = { Text("放弃修改？") },
            text = { Text("当前内容尚未保存，放弃后将丢失全部修改。") },
            confirmButton = { TextButton(onClick = { confirmDiscard = false; onClose() }) { Text("放弃修改", color = MaterialTheme.colorScheme.error) } },
            dismissButton = { TextButton(onClick = { confirmDiscard = false }) { Text("继续编辑") } },
        )
    }
}

private fun parentOf(path: String): String {
    if (path == "/") return "/"
    val p = path.trimEnd('/')
    val i = p.lastIndexOf('/')
    return if (i <= 0) "/" else p.substring(0, i)
}

private fun formatTime(mtime: String): String = runCatching {
    OffsetDateTime.parse(mtime).format(DateTimeFormatter.ofPattern("MM-dd HH:mm"))
}.getOrElse { mtime.take(16) }
