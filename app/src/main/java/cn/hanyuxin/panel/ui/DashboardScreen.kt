// DashboardScreen.kt —— 概览（工行轻简风首页信息架构）：
// ① 通栏青绿渐变资产总览头（圆角收尾，底部半透明快捷宫格：网站/数据库/商店/终端）
// ② 工行式消息通知条（红色「消息」标签 + 系统信息）
// ③ 「账户明细」式监控列表卡（CPU/内存/磁盘/负载=左右行：名称+细进度条+数值）
// ④ 趋势卡（金融收益曲线位）+ 系统信息。
package cn.hanyuxin.panel.ui

import androidx.compose.foundation.Canvas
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
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.AccountTree
import androidx.compose.material.icons.outlined.ArrowDownward
import androidx.compose.material.icons.outlined.ArrowUpward
import androidx.compose.material.icons.outlined.Cloud
import androidx.compose.material.icons.outlined.Devices
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.Extension
import androidx.compose.material.icons.outlined.Language
import androidx.compose.material.icons.outlined.Memory
import androidx.compose.material.icons.outlined.Notifications
import androidx.compose.material.icons.outlined.Schedule
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material.icons.outlined.Security
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.Storage
import androidx.compose.material.icons.outlined.VpnKey
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalLifecycleOwner
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import cn.hanyuxin.panel.data.Api
import cn.hanyuxin.panel.data.DashboardSummary
import cn.hanyuxin.panel.data.ServerInfo
import cn.hanyuxin.panel.data.ServerStore
import cn.hanyuxin.panel.data.clientFor
import kotlinx.coroutines.delay

// 青绿渐变头（工行轻简风）：与 BankUi 共用同一品牌渐变
internal val HeroBrush = BankHeroBrush
private val TrackGray = Color(0xFFF0EEE8)
private val Hairline = Color(0xFFEFEBE2)
private val LabelGray = Color(0xFF857E70)

/** 使用率色阶：低=绿 / 中=琥珀 / 高=红。 */
private fun tierColor(p: Float): Color = when {
    p < 0.5f -> OkGreen
    p < 0.8f -> WarnAmber
    else -> DangerRed
}

/** 区块标题（金融 SectionHeader 式）：加粗标题 + 右侧文字动作，无底色条。 */
@Composable
private fun SectionBar(title: String, trailing: (@Composable () -> Unit)? = null) {
    Row(
        Modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp, vertical = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(title, fontSize = 15.sp, fontWeight = FontWeight.Bold)
        Spacer(Modifier.weight(1f))
        trailing?.invoke()
    }
}

/** 浅底状态 pill。 */
@Composable
private fun StatePill(text: String, tint: Color) {
    Text(
        text,
        fontSize = 11.sp, fontWeight = FontWeight.Bold,
        color = tint,
        modifier = Modifier
            .background(tint.copy(alpha = 0.10f), RoundedCornerShape(5.dp))
            .padding(horizontal = 6.dp, vertical = 2.dp),
    )
}

/** 图例：色点 + 文字。 */
@Composable
private fun Legend(label: String, color: Color) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.size(8.dp).background(color, CircleShape))
        Spacer(Modifier.width(4.dp))
        Text(label, fontSize = 10.sp, color = LabelGray)
    }
}

/** 双序列趋势图（金融收益曲线式）：圆头折线 + 淡填充。 */
@Composable
private fun TrendChart(
    v1: List<Double>, c1: Color,
    v2: List<Double>, c2: Color,
    yMax: Double,
    modifier: Modifier = Modifier,
) {
    Canvas(modifier.fillMaxWidth().height(150.dp)) {
        if (v1.size < 2 || yMax <= 0.0) return@Canvas
        fun series(values: List<Double>, color: Color) {
            if (values.size < 2) return
            val stepX = size.width / (values.size - 1)
            val path = Path()
            values.forEachIndexed { i, v ->
                val y = size.height - (v.coerceIn(0.0, yMax) / yMax * size.height).toFloat()
                if (i == 0) path.moveTo(0f, y) else path.lineTo(i * stepX, y)
            }
            drawPath(path, color, style = Stroke(width = 4f, cap = StrokeCap.Round, join = StrokeJoin.Round))
            val fill = Path().apply {
                addPath(path)
                lineTo(size.width, size.height)
                lineTo(0f, size.height)
                close()
            }
            drawPath(fill, color.copy(alpha = 0.10f))
        }
        series(v2, c2)
        series(v1, c1)
    }
}

/** 「账户明细」式监控行：左侧名称，中间细进度条，右侧大号数值（强调橙/色阶）。 */
@Composable
private fun MetricRow(title: String, progress: Float, value: String, sub: String) {
    val tint = tierColor(progress)
    Column(Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 11.dp)) {
        Row(verticalAlignment = Alignment.Bottom) {
            Text(title, fontSize = 14.sp, color = MaterialTheme.colorScheme.onSurface)
            Spacer(Modifier.weight(1f))
            Text(
                value,
                fontSize = 20.sp, fontWeight = FontWeight.Bold,
                color = MaterialTheme.colorScheme.onSurface,
            )
        }
        Spacer(Modifier.height(7.dp))
        Box(
            Modifier
                .fillMaxWidth()
                .height(6.dp)
                .clip(RoundedCornerShape(3.dp))
                .background(TrackGray),
        ) {
            Box(
                Modifier
                    .fillMaxWidth(maxOf(0.02f, progress.coerceIn(0f, 1f)))
                    .height(6.dp)
                    .background(tint),
            )
        }
        Spacer(Modifier.height(5.dp))
        Text(sub, fontSize = 11.sp, color = LabelGray)
    }
}

@Composable
fun DashboardScreen(server: ServerInfo) {
    var data by remember(server.host) { mutableStateOf<DashboardSummary?>(null) }
    var err by remember { mutableStateOf<String?>(null) }
    var retry by remember { mutableStateOf(0) }

    // 生命周期门控：ON_STOP 暂停轮询、ON_START 恢复，避免后台页面持续打接口。
    val lifecycleOwner = LocalLifecycleOwner.current
    var polling by remember { mutableStateOf(true) }
    DisposableEffect(lifecycleOwner) {
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_START -> polling = true
                Lifecycle.Event.ON_STOP -> polling = false
                else -> {}
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
    }

    LaunchedEffect(server.host, retry) {
        while (true) {
            if (!polling) { delay(500); continue } // 后台挂起：循环顶短等待空转，回前台自动续跑
            apiGuard(onError = { err = (it::class.simpleName ?: "Error") + ": " + (it.message ?: "无详情") }) {
                Api.dashboard(clientFor(server))
            }?.let { data = it; err = null }
            delay(3000)
        }
    }

    val d = data
    val cur = d?.current
    val loadPct = ((cur?.load1 ?: 0.0) / 4.0).coerceIn(0.0, 1.0).toFloat()
    val uptimeDays = (d?.host?.uptime ?: 0) / 86400

    Column(Modifier.fillMaxSize().background(MaterialTheme.colorScheme.background)) {
        LazyColumn(Modifier.fillMaxSize(), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            if (d == null) {
                item {
                    Column(Modifier.padding(16.dp)) {
                        Spacer(Modifier.height(10.dp))
                        if (err == null) {
                            LoadingView()
                        } else {
                            // 首屏加载失败：不再恒显加载，展示错误并支持手动重试（retry 变化重启加载协程）
                            ErrorBanner(err)
                            Spacer(Modifier.height(10.dp))
                            ActionChip("重试", false) { retry++ }
                        }
                    }
                }
                return@LazyColumn
            }

            // ---- ① 通栏青绿渐变资产总览头（工行首页顶栏式，底部圆角收尾）----
            item {
                Box(
                    Modifier
                        .fillMaxWidth()
                        .background(HeroBrush, RoundedCornerShape(bottomStart = 26.dp, bottomEnd = 26.dp)),
                ) {
                    Column(Modifier.padding(start = 18.dp, end = 18.dp, top = 14.dp)) {
                        // 工行顶栏式品牌行：品牌名 + 消息铃铛（红点）+ 设置
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(
                                "寒语馨面板",
                                color = Color.White, fontSize = 16.sp, fontWeight = FontWeight.Bold,
                                modifier = Modifier.weight(1f),
                            )
                            Box(
                                Modifier
                                    .size(36.dp)
                                    .clip(RoundedCornerShape(11.dp))
                                    .background(Color.White.copy(alpha = 0.14f))
                                    .clickable { Router.push(Router.Route.Alerts(server, onClose = { Router.pop() })) },
                                contentAlignment = Alignment.Center,
                            ) {
                                Icon(Icons.Outlined.Notifications, "消息中心", tint = Color.White, modifier = Modifier.size(19.dp))
                                Box(
                                    Modifier
                                        .align(Alignment.TopEnd)
                                        .offset(x = (-7).dp, y = 6.dp)
                                        .size(8.dp)
                                        .background(Color(0xFFFF5147), CircleShape),
                                )
                            }
                            Spacer(Modifier.width(10.dp))
                            Box(
                                Modifier
                                    .size(36.dp)
                                    .clip(RoundedCornerShape(11.dp))
                                    .background(Color.White.copy(alpha = 0.14f))
                                    .clickable { Router.push(Router.Route.Settings(server)) },
                                contentAlignment = Alignment.Center,
                            ) {
                                Icon(Icons.Outlined.Settings, "系统设置", tint = Color.White, modifier = Modifier.size(19.dp))
                            }
                        }
                        Spacer(Modifier.height(12.dp))
                        // 工行式搜索胶囊：点击进入「功能直达」
                        Row(
                            Modifier
                                .fillMaxWidth()
                                .height(40.dp)
                                .clip(RoundedCornerShape(20.dp))
                                .background(Color.White.copy(alpha = 0.16f))
                                .clickable { Router.push(Router.Route.FuncSearch(server)) }
                                .padding(horizontal = 14.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Icon(Icons.Outlined.Search, null, tint = Color.White.copy(alpha = 0.85f), modifier = Modifier.size(17.dp))
                            Spacer(Modifier.width(8.dp))
                            Text(
                                "搜索功能，直达面板服务",
                                color = Color.White.copy(alpha = 0.75f), fontSize = 13.sp,
                            )
                        }
                        Spacer(Modifier.height(12.dp))
                        // 卡面行：主机徽章+主机名 / 右侧 IP
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Box(
                                Modifier
                                    .size(38.dp)
                                    .background(Color.White.copy(alpha = 0.20f), RoundedCornerShape(11.dp)),
                                contentAlignment = Alignment.Center,
                            ) {
                                Icon(Icons.Outlined.Dns, null, tint = Color.White, modifier = Modifier.size(21.dp))
                            }
                            Spacer(Modifier.width(11.dp))
                            Column(Modifier.weight(1f)) {
                                Text(
                                    d.host?.hostname ?: server.name.ifBlank { "服务器" },
                                    color = Color.White, fontSize = 17.sp, fontWeight = FontWeight.Bold,
                                )
                                Text(
                                    server.host.removePrefix("https://").removePrefix("http://"),
                                    color = Color.White.copy(alpha = 0.80f), fontSize = 11.sp,
                                )
                            }
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                Icon(Icons.Outlined.ArrowDownward, null, tint = Color.White, modifier = Modifier.size(12.dp))
                                Text(" " + humanRate(cur?.recv ?: 0), color = Color.White, fontSize = 11.sp, fontWeight = FontWeight.Bold)
                                Spacer(Modifier.width(8.dp))
                                Icon(Icons.Outlined.ArrowUpward, null, tint = Color.White, modifier = Modifier.size(12.dp))
                                Text(" " + humanRate(cur?.sent ?: 0), color = Color.White, fontSize = 11.sp, fontWeight = FontWeight.Bold)
                            }
                        }
                        Spacer(Modifier.height(14.dp))
                        // 「账户余额」式大数字
                        Text(
                            "已稳定运行 $uptimeDays 天",
                            color = Color.White, fontSize = 25.sp, fontWeight = FontWeight.Bold,
                            modifier = Modifier.align(Alignment.CenterHorizontally),
                        )
                        Text(
                            "CPU ${pct(cur?.cpu ?: 0.0)} · 内存 ${pct(cur?.mem_pct ?: 0.0)} · 负载 ${String.format("%.2f", cur?.load1 ?: 0.0)}",
                            color = Color.White.copy(alpha = 0.55f), fontSize = 12.sp,
                            modifier = Modifier.align(Alignment.CenterHorizontally),
                        )
                        Spacer(Modifier.height(16.dp))
                        // Hero 快捷宫格（工行「账户/资产/明细/支付」同款半透明快捷位）
                        Row(
                            Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceEvenly,
                        ) {
                            BankHeroTile(Icons.Outlined.Language, "网站", onClick = { Router.push(Router.Route.Sites(server)) })
                            BankHeroTile(Icons.Outlined.Storage, "数据库", onClick = { Router.push(Router.Route.Databases(server)) })
                            BankHeroTile(Icons.Outlined.Extension, "商店", onClick = { Router.push(Router.Route.AppStore(server)) })
                            BankHeroTile(Icons.Outlined.Terminal, "终端", onClick = { Router.push(Router.Route.Terminal(server)) })
                        }
                        Spacer(Modifier.height(14.dp))
                    }
                }
            }

            // ---- ② 工行式消息通知条（红色标签 + 系统信息一行）----
            item {
                Column(Modifier.padding(horizontal = 14.dp)) {
                    BankNoticeBar(
                        title = listOfNotNull(
                            d.host?.os,
                            d.host?.platform,
                            d.host?.kernel_arch,
                        ).joinToString(" · ").ifBlank { "系统信息" },
                        tag = "消息",
                    )
                }
            }

            // ---- ③ 常用功能 5 列宫格（工行首页宫格式，红/青绿交替）----
            item {
                SectionBar("常用功能", trailing = {
                    Text(
                        "全部 ›",
                        fontSize = 12.sp,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.clickable { Router.push(Router.Route.FuncSearch(server)) },
                    )
                })
            }
            item {
                Column(Modifier.padding(horizontal = 14.dp)) {
                    BankCard {
                        Column(Modifier.fillMaxWidth().padding(vertical = 4.dp)) {
                            val quick = listOf(
                                Triple(Icons.Outlined.Language, "网站", Router.Route.Sites(server)),
                                Triple(Icons.Outlined.Storage, "数据库", Router.Route.Databases(server)),
                                Triple(Icons.Outlined.Extension, "商店", Router.Route.AppStore(server)),
                                Triple(Icons.Outlined.Cloud, "Docker", Router.Route.Docker(server)),
                                Triple(Icons.Outlined.Terminal, "终端", Router.Route.Terminal(server)),
                                Triple(Icons.Outlined.Schedule, "计划任务", Router.Route.Cron(server)),
                                Triple(Icons.Outlined.Security, "防火墙", Router.Route.Firewall(server)),
                                Triple(Icons.Outlined.VpnKey, "SSL", Router.Route.Certs(server)),
                                Triple(Icons.Outlined.Memory, "进程", Router.Route.Proc(server)),
                                Triple(Icons.Outlined.Devices, "多机", Router.Route.MultiDevice(server)),
                            )
                            quick.chunked(5).forEach { rowItems ->
                                Row(Modifier.fillMaxWidth()) {
                                    rowItems.forEachIndexed { index, (icon, title, route) ->
                                        Box(Modifier.weight(1f), contentAlignment = Alignment.Center) {
                                            BankTile(
                                                icon = icon,
                                                title = title,
                                                tint = if (index % 2 == 0) BrandGold else InfoSky,
                                                modifier = Modifier.fillMaxWidth(),
                                                onClick = { Router.push(route) },
                                            )
                                        }
                                    }
                                    repeat(5 - rowItems.size) { Box(Modifier.weight(1f)) }
                                }
                            }
                        }
                    }
                }
            }

            // ---- ④ 账户明细式监控列表（分组条 + 白卡行列表）----
            item { SectionBar("资源监控") { StatePill("实时", BrandGold) } }
            item {
                Column(Modifier.padding(horizontal = 14.dp)) {
                    PanelCard {
                        MetricRow(
                            "CPU 使用率",
                            ((cur?.cpu ?: 0.0) / 100.0).toFloat(),
                            pct(cur?.cpu ?: 0.0),
                            "负载 ${String.format("%.2f", cur?.load1 ?: 0.0)} · 4 核",
                        )
                        Box(Modifier.fillMaxWidth().height(0.7.dp).background(Hairline))
                        MetricRow(
                            "内存使用率",
                            ((cur?.mem_pct ?: 0.0) / 100.0).toFloat(),
                            pct(cur?.mem_pct ?: 0.0),
                            "${humanSize(cur?.mem_used ?: 0)} / ${humanSize(cur?.mem_total ?: 0)}",
                        )
                        // 磁盘：渲染全部挂载点（此前仅显示 firstOrNull，多盘机器漏显其余磁盘）
                        d.disks.forEach { disk ->
                            Box(Modifier.fillMaxWidth().height(0.7.dp).background(Hairline))
                            MetricRow(
                                "磁盘 ${disk.mount}",
                                (disk.used_pct / 100.0).toFloat(),
                                pct(disk.used_pct),
                                "${humanSize(disk.used)} / ${humanSize(disk.total)} · ${disk.fs}",
                            )
                        }
                        Box(Modifier.fillMaxWidth().height(0.7.dp).background(Hairline))
                        MetricRow(
                            "系统负载",
                            loadPct,
                            String.format("%.2f", cur?.load1 ?: 0.0),
                            if (loadPct < 0.5f) "流畅 · 4 核" else if (loadPct < 0.8f) "正常 · 4 核" else "繁忙 · 4 核",
                        )
                    }
                }
            }

            // ---- ⑤ 趋势卡（金融收益曲线位）----
            item { SectionBar("运行趋势") }
            item {
                Column(Modifier.padding(horizontal = 14.dp)) {
                    PanelCard {
                        val mode = remember { mutableStateOf(0) }
                        Segmented(listOf("CPU", "内存", "网速"), mode.value, onSelect = { mode.value = it })
                        Spacer(Modifier.height(10.dp))
                        when (mode.value) {
                            1 -> {
                                val memMax = maxOf(10.0, (d.history.maxOfOrNull { it.mem_pct } ?: 0.0) * 1.15)
                                Row(verticalAlignment = Alignment.CenterVertically) {
                                    Text("内存使用率（量程 ${memMax.toInt()}%）", fontSize = 11.sp, color = LabelGray)
                                    Spacer(Modifier.weight(1f))
                                    Legend("内存", InfoSky)
                                }
                                Spacer(Modifier.height(4.dp))
                                TrendChart(d.history.map { it.mem_pct }, InfoSky, emptyList(), Color.Transparent, memMax)
                            }
                            2 -> {
                                val peak = maxOf(
                                    d.history.maxOfOrNull { it.recv.toDouble() } ?: 1.0,
                                    d.history.maxOfOrNull { it.sent.toDouble() } ?: 1.0,
                                    1.0,
                                ) * 1.1
                                Row(verticalAlignment = Alignment.CenterVertically) {
                                    Text("网络速率", fontSize = 11.sp, color = LabelGray)
                                    Spacer(Modifier.weight(1f))
                                    Legend("下载", ChartBlue)
                                    Spacer(Modifier.width(10.dp))
                                    Legend("上传", ChartOrange)
                                }
                                Spacer(Modifier.height(4.dp))
                                TrendChart(
                                    d.history.map { it.recv.toDouble() }, ChartBlue,
                                    d.history.map { it.sent.toDouble() }, ChartOrange,
                                    peak,
                                )
                            }
                            else -> {
                                val cpuMax = maxOf(5.0, (d.history.maxOfOrNull { it.cpu } ?: 0.0) * 1.15)
                                Row(verticalAlignment = Alignment.CenterVertically) {
                                    Text("CPU 使用率（量程 ${cpuMax.toInt()}%）", fontSize = 11.sp, color = LabelGray)
                                    Spacer(Modifier.weight(1f))
                                    Legend("CPU", BrandGold)
                                }
                                Spacer(Modifier.height(4.dp))
                                TrendChart(d.history.map { it.cpu }, BrandGold, emptyList(), Color.Transparent, cpuMax)
                            }
                        }
                    }
                }
            }

            // ---- ⑥ 系统信息键值卡 ----
            item { SectionBar("系统信息") }
            item {
                Column(Modifier.padding(horizontal = 14.dp)) {
                    PanelCard {
                        d.host?.let {
                            KeyValue("主机名", it.hostname, mono = true)
                            KeyValue("系统", listOfNotNull(it.os, it.platform, it.platform_family).joinToString(" "))
                            val kernel = "${it.kernel_version} ${it.kernel_arch}".trim()
                            if (kernel.isNotEmpty()) KeyValue("内核", kernel, mono = true)
                            if (it.uptime > 0) KeyValue("运行时长", humanUptime(it.uptime))
                        }
                    }
                    Spacer(Modifier.height(6.dp))
                }
            }
        }
    }
}

private fun humanUptime(seconds: Long): String {
    val days = seconds / 86400
    val hours = (seconds % 86400) / 3600
    val minutes = (seconds % 3600) / 60
    return when {
        days > 0 -> "$days 天 $hours 小时"
        hours > 0 -> "$hours 小时 $minutes 分钟"
        else -> "$minutes 分钟"
    }
}
