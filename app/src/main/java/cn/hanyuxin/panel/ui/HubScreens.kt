// HubScreens.kt —— 银行 APP 功能中心：分组白卡 + 4 列宫格，图标金色/藏蓝两套。
package cn.hanyuxin.panel.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.AccountTree
import androidx.compose.material.icons.outlined.Alarm
import androidx.compose.material.icons.outlined.Cloud
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.Extension
import androidx.compose.material.icons.outlined.Language
import androidx.compose.material.icons.outlined.Memory
import androidx.compose.material.icons.outlined.Notifications
import androidx.compose.material.icons.outlined.People
import androidx.compose.material.icons.outlined.Schedule
import androidx.compose.material.icons.outlined.Security
import androidx.compose.material.icons.outlined.Storage
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material.icons.outlined.VpnKey
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.unit.dp
import cn.hanyuxin.panel.data.ServerInfo

private data class HubItem(val title: String, val icon: ImageVector, val tint: Color, val route: Router.Route)

@Composable
fun ServiceHubScreen(server: ServerInfo) {
    val items = listOf(
        HubItem("网站", Icons.Outlined.Language, BrandGold, Router.Route.Sites(server)),
        HubItem("数据库", Icons.Outlined.Storage, BrandGold, Router.Route.Databases(server)),
        HubItem("软件商店", Icons.Outlined.Extension, BrandGold, Router.Route.AppStore(server)),
        HubItem("Docker", Icons.Outlined.Cloud, BrandGold, Router.Route.Docker(server)),
        HubItem("终端", Icons.Outlined.Terminal, BrandGold, Router.Route.Terminal(server)),
    )
    HubGroups(listOf("站点与服务" to items))
}

@Composable
fun OpsHubScreen(server: ServerInfo) {
    val items = listOf(
        HubItem("计划任务", Icons.Outlined.Schedule, InfoSky, Router.Route.Cron(server)),
        HubItem("告警策略", Icons.Outlined.Alarm, InfoSky, Router.Route.Alerts(server, onClose = { Router.pop() })),
        HubItem("进程管理", Icons.Outlined.Memory, InfoSky, Router.Route.Proc(server)),
        HubItem("节点管理", Icons.Outlined.AccountTree, InfoSky, Router.Route.Nodes(server)),
        HubItem("防火墙", Icons.Outlined.Security, InfoSky, Router.Route.Firewall(server)),
        HubItem("SSL 证书", Icons.Outlined.VpnKey, InfoSky, Router.Route.Certs(server)),
        HubItem("审计日志", Icons.Outlined.Description, InfoSky, Router.Route.Audit(server)),
        HubItem("通知与存储", Icons.Outlined.Notifications, InfoSky, Router.Route.Notify(server)),
        HubItem("用户管理", Icons.Outlined.People, InfoSky, Router.Route.Users(server)),
    )
    HubGroups(listOf("系统运维" to items))
}

@Composable
private fun HubGroups(groups: List<Pair<String, List<HubItem>>>) {
    LazyColumn(
        modifier = Modifier.fillMaxSize(),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        groups.forEach { (groupTitle, items) ->
            item(key = groupTitle) {
                BankSectionHeader(title = groupTitle, modifier = Modifier.padding(top = 8.dp, bottom = 3.dp))
            }
            items.chunked(4).forEachIndexed { rowIndex, rowItems ->
                item("row-$groupTitle-$rowIndex") {
                    Column(Modifier.padding(horizontal = 14.dp)) {
                        BankCard(Modifier.padding(vertical = 4.dp)) {
                            Column(Modifier.padding(vertical = 4.dp)) {
                                rowItems.forEachIndexed { index, it ->
                                    Row(Modifier.fillMaxWidth()) {
                                        Box(Modifier.weight(1f)) {
                                            BankTile(
                                                icon = it.icon,
                                                title = it.title,
                                                tint = it.tint,
                                                onClick = { Router.push(it.route) },
                                            )
                                        }
                                        if (index == rowItems.size - 1 && rowItems.size < 4) {
                                            repeat(4 - rowItems.size) {
                                                Box(Modifier.weight(1f))
                                            }
                                        }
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
