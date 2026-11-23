// DashboardScreen.kt —— 概览（真金融 APP 首页信息架构，华夏鎏金风）：
// ① 通栏金渐变资产总览卡（主机名=卡号，运行天数=大号「资产」数字，IP+上下行网速做卡面小字）
// ② 白底 4 列快接宫格（网站/数据库/软件商店/Docker/终端/计划任务/防火墙/SSL）
// ③ 公告条（金色图标+系统信息）
// ④ 「账户明细」式监控列表卡（CPU/内存/磁盘/负载=左右行：名称+细进度条+数值，非宫格）
// ⑤ 趋势卡（金融收益曲线位）+ 系统信息。
package cn.hanyuxin.panel.ui

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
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
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.ArrowDownward
import androidx.compose.material.icons.outlined.ArrowUpward
import androidx.compose.material.icons.outlined.Campaign
import androidx.compose.material.icons.outlined.Cloud
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.Extension
import androidx.compose.material.icons.outlined.Language
import androidx.compose.material.icons.outlined.Schedule
import androidx.compose.material.icons.outlined.Security
import androidx.compose.material.icons.outlined.Storage
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material.icons.outlined.VpnKey
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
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
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import cn.hanyuxin.panel.data.Api
import cn.hanyuxin.panel.data.DashboardSummary
import cn.hanyuxin.panel.data.ServerInfo
import cn.hanyuxin.panel.data.ServerStore
import cn.hanyuxin.panel.data.clientFor
import kotlinx.coroutines.delay

// 鎏金头卡渐变（华夏金）
internal val HeroBrush = Brush.verticalGradient(listOf(Color(0xFFB8863B), Color(0xFFE0BE6E)))
private val TrackGray = Color(0xFFF0EEE8)
private val Hairline = Color(0xFFEFEBE2)
private val LabelGray = Color(0xFF857E70)

/** 快接宫格项。 */
private data class QuickItem(val title: String, val icon: ImageVector, val tint: Color, val route: Router.Route)

/** 使用率色阶：低=绿 / 中=琥珀 / 高=红。 */
private fun tierColor(p: Float): Color = when {
    p < 0.5f -> OkGreen
    p < 0.8f -> WarnAmber
    else -> DangerRed
}

/** 白底区块分组条（华夏「账户服务」式）：浅灰底条 + 加粗标题 + 右侧可选组件。 */
@Composable
private fun SectionBar(title: String, trailing: (@Composable () -> Unit)? = null) {
    Row(
        Modifier
            .fillMaxWidth()
            .background(MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.6f))
            .padding(horizontal = 14.dp, vertical = 7.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(title, fontSize = 13.sp, fontWeight = FontWeight.Bold)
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

    LaunchedEffect(server.host) {
        while (true) {
            runCatching { Api.dashboard(clientFor(server)) }
                .onSuccess { data = it; err = null }
                .onFailure { err = (it::class.simpleName ?: "Error") + ": " + (it.message ?: "无详情") }
            delay(3000)
        }
    }

    val d = data
    val cur = d?.current
    val loadPct = ((cur?.load1 ?: 0.0) / 4.0).coerceIn(0.0, 1.0).toFloat()
    val disk = d?.disks?.firstOrNull()
    val uptimeDays = (d?.host?.uptime ?: 0) / 86400

    // 快接宫格（对应银行首页「账户/转账/无卡取现/信用卡」位）
    val quickItems = listOf(
        QuickItem("网站", Icons.Outlined.Language, BrandBlue, Router.Route.Sites(server)),
        QuickItem("数据库", Icons.Outlined.Storage, InfoSky, Router.Route.Databases(server)),
        QuickItem("软件商店", Icons.Outlined.Extension, BrandGold, Router.Route.AppStore(server)),
        QuickItem("Docker", Icons.Outlined.Cloud, OkGreen, Router.Route.Docker(server)),
        QuickItem("终端", Icons.Outlined.Terminal, BrandBlueDeep, Router.Route.Terminal(server)),
        QuickItem("计划任务", Icons.Outlined.Schedule, BrandBlue, Router.Route.Cron(server)),
        QuickItem("防火墙", Icons.Outlined.Security, DangerRed, Router.Route.Firewall(server)),
        QuickItem("SSL 证书", Icons.Outlined.VpnKey, BrandGold, Router.Route.Certs(server)),
    )

    Column(Modifier.fillMaxSize().background(MaterialTheme.colorScheme.background)) {
        LazyColumn(Modifier.fillMaxSize(), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            if (d == null) {
                item {
                    Column(Modifier.padding(16.dp)) {
                        Spacer(Modifier.height(10.dp))
                        LoadingView()
                        ErrorBanner(err)
                    }
                }
                return@LazyColumn
            }

            // ---- ① 通栏金渐变资产总览卡（余额卡式）----
            item {
                Box(Modifier.fillMaxWidth().background(HeroBrush)) {
                    Column(Modifier.padding(start = 18.dp, end = 18.dp, top = 16.dp)) {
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
                        Spacer(Modifier.height(16.dp))
                        // 「可用额度」式大数字：运行天数
                        Text("运行天数", color = Color.White.copy(alpha = 0.85f), fontSize = 12.sp)
                        Spacer(Modifier.height(2.dp))
                        Row(verticalAlignment = Alignment.Bottom) {
                            Text(
                                "$uptimeDays",
                                color = Color.White, fontSize = 40.sp, fontWeight = FontWeight.Bold,
                            )
                            Spacer(Modifier.width(6.dp))
                            Text(
                                "天 · 稳定运行中",
                                color = Color.White.copy(alpha = 0.90f), fontSize = 13.sp,
                                modifier = Modifier.padding(bottom = 8.dp),
                            )
                        }
                        Spacer(Modifier.height(10.dp))
                        // 底部细白进度条：内存占用（余额卡可用额度条的隐喻）
                        val memP = ((cur?.mem_pct ?: 0.0) / 100.0).toFloat()
                        Box(
                            Modifier
                                .fillMaxWidth()
                                .height(4.dp)
                                .clip(RoundedCornerShape(2.dp))
                                .background(Color.White.copy(alpha = 0.30f)),
                        ) {
                            Box(
                                Modifier
                                    .fillMaxWidth(maxOf(0.04f, memP))
                                    .height(4.dp)
                                    .background(Color.White),
                            )
                        }
                        Spacer(Modifier.height(3.dp))
                        Text(
                            "内存占用 ${pct(cur?.mem_pct ?: 0.0)} · CPU ${pct(cur?.cpu ?: 0.0)} · 负载 ${String.format("%.2f", cur?.load1 ?: 0.0)}",
                            color = Color.White.copy(alpha = 0.85f), fontSize = 11.sp,
                        )
                        Spacer(Modifier.height(14.dp))
                    }
                }
            }

            // ---- ② 快接宫格（4 列白卡，2 行）----
            item {
                Column(Modifier.padding(horizontal = 14.dp)) {
                    PanelCard {
                        Row(
                            Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceEvenly,
                        ) {
                            quickItems.take(4).forEach { qi ->
                                Column(
                                    horizontalAlignment = Alignment.CenterHorizontally,
                                    modifier = Modifier
                                        .clickable { Router.push(qi.route) }
                                        .padding(vertical = 6.dp),
                                ) {
                                    IconBadge(qi.icon, qi.tint, badge = 40.dp, iconSize = 21.dp)
                                    Spacer(Modifier.height(6.dp))
                                    Text(qi.title, fontSize = 12.sp, textAlign = TextAlign.Center, maxLines = 1)
                                }
                            }
                        }
                        Spacer(Modifier.height(10.dp))
                        Row(
                            Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceEvenly,
                        ) {
                            quickItems.drop(4).forEach { qi ->
                                Column(
                                    horizontalAlignment = Alignment.CenterHorizontally,
                                    modifier = Modifier
                                        .clickable { Router.push(qi.route) }
                                        .padding(vertical = 6.dp),
                                ) {
                                    IconBadge(qi.icon, qi.tint, badge = 40.dp, iconSize = 21.dp)
                                    Spacer(Modifier.height(6.dp))
                                    Text(qi.title, fontSize = 12.sp, textAlign = TextAlign.Center, maxLines = 1)
                                }
                            }
                        }
                    }
                }
            }

            // ---- ③ 公告条（系统信息一行，金色喇叭）----
            item {
                Column(Modifier.padding(horizontal = 14.dp)) {
                    Row(
                        Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(10.dp))
                            .background(MaterialTheme.colorScheme.surface)
                            .padding(horizontal = 12.dp, vertical = 9.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Icon(Icons.Outlined.Campaign, null, tint = BrandGold, modifier = Modifier.size(16.dp))
                        Spacer(Modifier.width(8.dp))
                        Text(
                            listOfNotNull(
                                d.host?.os,
                                d.host?.platform,
                                d.host?.kernel_arch,
                            ).joinToString(" · ").ifBlank { "系统信息" },
                            fontSize = 12.sp,
                            color = MaterialTheme.colorScheme.onSurface,
                            maxLines = 1,
                        )
                        Spacer(Modifier.weight(1f))
                        Text("详情", fontSize = 12.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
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
                        Box(Modifier.fillMaxWidth().height(0.7.dp).background(Hairline))
                        MetricRow(
                            "磁盘 ${disk?.mount ?: "/"}",
                            ((disk?.used_pct ?: 0.0) / 100.0).toFloat(),
                            pct(disk?.used_pct ?: 0.0),
                            "${humanSize(disk?.used ?: 0)} / ${humanSize(disk?.total ?: 0)} · ${disk?.fs ?: "-"}",
                        )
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
