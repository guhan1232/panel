// HubScreens.kt —— 「服务」「运维」宫格入口页（华夏服务页布局）：
// 白底 + 浅灰分组条（站点与服务/系统运维）+ 4 列图标宫格（图标+文字，点击进各功能页）。
package cn.hanyuxin.panel.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.AccountTree
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.Notifications
import androidx.compose.material.icons.outlined.People
import androidx.compose.material.icons.outlined.Alarm
import androidx.compose.material.icons.outlined.Cloud
import androidx.compose.material.icons.outlined.Extension
import androidx.compose.material.icons.outlined.Language
import androidx.compose.material.icons.outlined.Memory
import androidx.compose.material.icons.outlined.Schedule
import androidx.compose.material.icons.outlined.Security
import androidx.compose.material.icons.outlined.Storage
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material.icons.outlined.VpnKey
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import cn.hanyuxin.panel.data.ServerInfo

private data class HubItem(val title: String, val icon: ImageVector, val tint: Color, val route: Router.Route)

/** 站点与服务宫格：网站 / 数据库 / 软件商店 / Docker / 终端。 */
@Composable
fun ServiceHubScreen(server: ServerInfo) {
    val items = listOf(
        HubItem("网站", Icons.Outlined.Language, BrandBlue, Router.Route.Sites(server)),
        HubItem("数据库", Icons.Outlined.Storage, InfoSky, Router.Route.Databases(server)),
        HubItem("软件商店", Icons.Outlined.Extension, BrandGold, Router.Route.AppStore(server)),
        HubItem("Docker", Icons.Outlined.Cloud, OkGreen, Router.Route.Docker(server)),
        HubItem("终端", Icons.Outlined.Terminal, BrandBlueDeep, Router.Route.Terminal(server)),
    )
    HubGrid(listOf("站点与服务" to items))
}

/** 系统运维宫格：计划任务 / 告警 / 进程 / 节点 / 防火墙 / SSL 证书 / 审计 / 通知 / 用户。 */
@Composable
fun OpsHubScreen(server: ServerInfo) {
    val items = listOf(
        HubItem("计划任务", Icons.Outlined.Schedule, BrandBlue, Router.Route.Cron(server)),
        HubItem("告警策略", Icons.Outlined.Alarm, WarnAmber, Router.Route.Alerts(server, onClose = { Router.pop() })),
        HubItem("进程管理", Icons.Outlined.Memory, InfoSky, Router.Route.Proc(server)),
        HubItem("节点管理", Icons.Outlined.AccountTree, OkGreen, Router.Route.Nodes(server)),
        HubItem("防火墙", Icons.Outlined.Security, DangerRed, Router.Route.Firewall(server)),
        HubItem("SSL 证书", Icons.Outlined.VpnKey, BrandGold, Router.Route.Certs(server)),
        HubItem("审计日志", Icons.Outlined.Description, BrandBlueDeep, Router.Route.Audit(server)),
        HubItem("通知与存储", Icons.Outlined.Notifications, InfoSky, Router.Route.Notify(server)),
        HubItem("用户管理", Icons.Outlined.People, BrandBlue, Router.Route.Users(server)),
    )
    HubGrid(listOf("系统运维" to items))
}

/** 华夏服务页式宫格：分组条（浅灰）+ 4 列图标宫格；标题只出现在分组条里。 */
@Composable
private fun HubGrid(groups: List<Pair<String, List<HubItem>>>) {
    LazyVerticalGrid(
        columns = GridCells.Fixed(4),
        modifier = Modifier.fillMaxSize(),
        verticalArrangement = Arrangement.spacedBy(18.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        groups.forEach { (groupTitle, items) ->
            // 分组条：跨满 4 列
            item(span = { GridItemSpan(maxLineSpan) }) {
                Row(
                    Modifier
                        .fillMaxWidth()
                        .background(MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.6f))
                        .padding(horizontal = 14.dp, vertical = 7.dp),
                ) {
                    Text(groupTitle, fontSize = 13.sp, fontWeight = FontWeight.Bold)
                }
            }
            items(items) { it ->
                Column(
                    horizontalAlignment = Alignment.CenterHorizontally,
                    modifier = Modifier
                        .fillMaxWidth()
                        .clickable { Router.push(it.route) }
                        .padding(top = 14.dp, bottom = 2.dp),
                ) {
                    IconBadge(it.icon, it.tint, badge = 40.dp, iconSize = 21.dp)
                    Spacer(Modifier.height(7.dp))
                    Text(
                        it.title,
                        fontSize = 12.sp,
                        color = MaterialTheme.colorScheme.onSurface,
                        textAlign = TextAlign.Center,
                        maxLines = 1,
                    )
                }
            }
        }
        // 底部留白
        item(span = { GridItemSpan(maxLineSpan) }) { Spacer(Modifier.height(24.dp)) }
    }
}
