// HubScreens.kt —— 工行轻简风功能中心：分组白卡 + 5 列宫格（红/青绿交替），
// 以及「功能直达」全局搜索页（金融 APP 顶部搜索形态）。
package cn.clupanel.panel.ui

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
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.KeyboardArrowRight
import androidx.compose.material.icons.outlined.AccountTree
import androidx.compose.material.icons.outlined.Alarm
import androidx.compose.material.icons.outlined.Cloud
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.Devices
import androidx.compose.material.icons.outlined.Extension
import androidx.compose.material.icons.outlined.Language
import androidx.compose.material.icons.outlined.Memory
import androidx.compose.material.icons.outlined.Notifications
import androidx.compose.material.icons.outlined.People
import androidx.compose.material.icons.outlined.Schedule
import androidx.compose.material.icons.outlined.Security
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.Storage
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material.icons.outlined.VpnKey
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import cn.clupanel.panel.data.ServerInfo

private data class HubItem(val title: String, val icon: ImageVector, val tint: Color, val route: Router.Route)

/** 服务页 5 列宫格（红/青绿交替）。 */
@Composable
fun ServiceHubScreen(server: ServerInfo) {
    val items = listOf(
        HubItem("网站", Icons.Outlined.Language, BrandGold, Router.Route.Sites(server)),
        HubItem("数据库", Icons.Outlined.Storage, InfoSky, Router.Route.Databases(server)),
        HubItem("软件商店", Icons.Outlined.Extension, BrandGold, Router.Route.AppStore(server)),
        HubItem("Docker", Icons.Outlined.Cloud, InfoSky, Router.Route.Docker(server)),
        HubItem("终端", Icons.Outlined.Terminal, BrandGold, Router.Route.Terminal(server)),
    )
    HubGroups(listOf("站点与服务" to items))
}

/** 运维页 5 列宫格（青绿为主）。 */
@Composable
fun OpsHubScreen(server: ServerInfo) {
    val items = listOf(
        HubItem("计划任务", Icons.Outlined.Schedule, InfoSky, Router.Route.Cron(server)),
        HubItem("告警策略", Icons.Outlined.Alarm, BrandGold, Router.Route.Alerts(server, onClose = { Router.pop() })),
        HubItem("进程管理", Icons.Outlined.Memory, InfoSky, Router.Route.Proc(server)),
        HubItem("多机管理", Icons.Outlined.Devices, InfoSky, Router.Route.MultiDevice(server)),
        HubItem("防火墙", Icons.Outlined.Security, BrandGold, Router.Route.Firewall(server)),
        HubItem("SSL 证书", Icons.Outlined.VpnKey, InfoSky, Router.Route.Certs(server)),
        HubItem("审计日志", Icons.Outlined.Description, InfoSky, Router.Route.Audit(server)),
        HubItem("通知与存储", Icons.Outlined.Notifications, BrandGold, Router.Route.Notify(server)),
        HubItem("用户管理", Icons.Outlined.People, InfoSky, Router.Route.Users(server)),
        HubItem("系统设置", Icons.Outlined.Settings, BrandGold, Router.Route.Settings(server)),
    )
    HubGroups(listOf("系统运维" to items))
}

@Composable
private fun HubGroups(groups: List<Pair<String, List<HubItem>>>) {
    LazyColumn(
        modifier = Modifier.fillMaxSize(),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        item {
            BankPageHeader(
                title = groups.firstOrNull()?.first ?: "功能",
                subtitle = "点击图标进入对应功能",
            )
        }
        groups.forEach { (groupTitle, items) ->
            item("card-$groupTitle") {
                Column(Modifier.padding(horizontal = 14.dp)) {
                    BankCard {
                        Column(Modifier.fillMaxWidth().padding(vertical = 4.dp)) {
                            if (groups.size > 1) {
                                BankSectionHeader(
                                    title = groupTitle,
                                    modifier = Modifier.padding(top = 6.dp, bottom = 4.dp),
                                )
                            }
                            items.chunked(5).forEachIndexed { rowIndex, rowItems ->
                                Row(Modifier.fillMaxWidth()) {
                                    rowItems.forEachIndexed { index, it ->
                                        Box(
                                            Modifier.weight(1f),
                                            contentAlignment = Alignment.Center,
                                        ) {
                                            BankTile(
                                                icon = it.icon,
                                                title = it.title,
                                                tint = it.tint,
                                                modifier = Modifier.fillMaxWidth(),
                                                onClick = { Router.push(it.route) },
                                            )
                                        }
                                    }
                                    repeat(5 - rowItems.size) {
                                        Box(Modifier.weight(1f))
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
        item { Spacer(Modifier.height(24.dp)) }
    }
}

// ---- 功能直达（全局搜索）----

/** 全部面板功能的扁平检索表。 */
private fun allFuncEntries(server: ServerInfo): List<HubItem> = listOf(
    HubItem("网站管理", Icons.Outlined.Language, BrandGold, Router.Route.Sites(server)),
    HubItem("数据库", Icons.Outlined.Storage, InfoSky, Router.Route.Databases(server)),
    HubItem("软件商店", Icons.Outlined.Extension, BrandGold, Router.Route.AppStore(server)),
    HubItem("Docker 容器", Icons.Outlined.Cloud, InfoSky, Router.Route.Docker(server)),
    HubItem("终端", Icons.Outlined.Terminal, BrandGold, Router.Route.Terminal(server)),
    HubItem("计划任务", Icons.Outlined.Schedule, InfoSky, Router.Route.Cron(server)),
    HubItem("告警策略", Icons.Outlined.Alarm, BrandGold, Router.Route.Alerts(server, onClose = { Router.pop() })),
    HubItem("进程管理", Icons.Outlined.Memory, InfoSky, Router.Route.Proc(server)),
    HubItem("多机管理", Icons.Outlined.Devices, InfoSky, Router.Route.MultiDevice(server)),
    HubItem("防火墙", Icons.Outlined.Security, BrandGold, Router.Route.Firewall(server)),
    HubItem("SSL 证书", Icons.Outlined.VpnKey, InfoSky, Router.Route.Certs(server)),
    HubItem("审计日志", Icons.Outlined.Description, InfoSky, Router.Route.Audit(server)),
    HubItem("通知与存储", Icons.Outlined.Notifications, BrandGold, Router.Route.Notify(server)),
    HubItem("用户管理", Icons.Outlined.People, InfoSky, Router.Route.Users(server)),
    HubItem("系统设置", Icons.Outlined.Settings, BrandGold, Router.Route.Settings(server)),
)

/** 功能直达页：搜索框过滤全部面板功能，点行直达（金融 APP 全局搜索形态）。 */
@Composable
fun FunctionSearchScreen(server: ServerInfo) {
    val all = remember(server.host) { allFuncEntries(server) }
    var query by remember { mutableStateOf("") }
    val filtered = if (query.isBlank()) all else all.filter { it.title.contains(query.trim(), ignoreCase = true) }

    Column(
        Modifier
            .fillMaxSize()
            .background(MaterialTheme.colorScheme.background),
    ) {
        BankPageHeader(
            title = "功能直达",
            subtitle = "输入名称，快速打开面板功能",
            showBack = true,
            onBack = { Router.pop() },
        )
        SearchField(
            value = query,
            onValueChange = { query = it },
            hint = "搜索：网站 / 终端 / 防火墙 …",
            modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp),
        )
        Spacer(Modifier.height(6.dp))
        LazyColumn(
            modifier = Modifier.fillMaxSize(),
            verticalArrangement = Arrangement.spacedBy(8.dp),
            contentPadding = androidx.compose.foundation.layout.PaddingValues(start = 14.dp, end = 14.dp, top = 4.dp, bottom = 20.dp),
        ) {
            items(filtered, key = { it.title }) { e ->
                BankCard(Modifier.clickable { Router.push(e.route) }) {
                    Row(
                        Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        IconBadge(e.icon, e.tint)
                        Spacer(Modifier.width(12.dp))
                        Text(e.title, fontSize = 14.sp, fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
                        Icon(
                            Icons.AutoMirrored.Outlined.KeyboardArrowRight,
                            contentDescription = null,
                            tint = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.width(18.dp),
                        )
                    }
                }
            }
            if (filtered.isEmpty()) {
                item { BankEmptyView("没有匹配「${query.trim()}」的功能") }
            }
        }
    }
}
