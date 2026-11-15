// 逐模板块修复 compose ports：在 Key 定位的模板块内，把返回参数里的 port 改成 port+":<内部端口>"
const fs = require('fs');
const p = 'internal/modules/appstore/appstore.go';
let lines = fs.readFileSync(p, 'utf8').split('\n');

// [Key 标识行片段, 内部端口(挂到该模板第一个 - %q), 第二端口(可选, 挂到第二个 - %q)]
const specs = [
  ['Key: "nginx", Name: "Nginx", Desc: "Web 服务器/反向代理（容器）"', '80'],
  ['Key: "redis", Name: "Redis 7"', '6379'],
  ['Key: "wordpress"', '80'],
  ['Key: "new-api"', '3000'],
  ['Key: "sub2api"', '8080'],
  ['Key: "discuz"', '80'],
  ['Key: "flarum"', '8888'],
  ['Key: "halo"', '8090'],
  ['Key: "postgresql", Name: "PostgreSQL 16"', '5432'],
  ['Key: "mongodb"', '27017'],
  ['Key: "memcached"', '11211'],
  ['Key: "rabbitmq"', '5672', '15672'],
  ['Key: "portainer"', '9443'],
  ['Key: "uptime-kuma"', '3001'],
  ['Key: "phpmyadmin"', '80'],
  ['Key: "grafana"', '3000'],
  ['Key: "vaultwarden"', '80'],
  ['Key: "adguardhome"', '3000/tcp'],
];

function blockRange(keyFrag) {
  const ki = lines.findIndex(l => l.includes(keyFrag));
  if (ki < 0) return null;
  // 模板块终点：下一个模板定义行（\t\tKey: "x", Name: 形态）或 var/func
  let end = lines.length;
  for (let i = ki + 1; i < lines.length; i++) {
    if (/^\t\tKey: "[a-z0-9-]+", Name: /.test(lines[i]) || lines[i].startsWith('var ') || lines[i].startsWith('func ')) { end = i; break; }
  }
  return [ki, end];
}

let applied = 0;
for (const [keyFrag, port1, port2] of specs) {
  const r = blockRange(keyFrag);
  if (!r) { console.log('MISS-KEY', keyFrag.slice(0, 30)); continue; }
  const [start, end] = r;
  // 找块内 return fmt.Sprintf(`...`) 的结尾行（含 `, port 或 amqp/mgmt 参数表）
  for (let i = start; i < end; i++) {
    const l = lines[i];
    if (!/`, .*nil$/.test(l) || !/,\s*(port|amqp|mgmt)/.test(l)) continue;
    // ports 模板行确认
    const hasPort = lines.slice(start, i).some(x => /- %q/.test(x));
    if (!hasPort) continue;
    // 参数表替换：port → port+":P1"；amqp/mgmt 对 rabbitmq
    let nl = l;
    if (keyFrag.includes('rabbitmq')) {
      nl = nl.replace(/\bamqp\b(?!\+)/g, 'amqp+":5672"').replace(/\bmgmt\b(?!\+)/g, 'mgmt+":15672"');
    } else {
      // 仅替换独立的 port 词（portOf/portParam/instPort 不动；p["port"] 不在此行）
      const inner = port1.replace('/tcp', '');
      nl = nl.replace(/\bport\b(?!\[|Of|Param|")/g, `port+"` + port1 + `"`);
    }
    if (nl !== l) { lines[i] = nl; applied++; }
    break; // 每块只处理第一个返回行
  }
}
fs.writeFileSync(p, lines.join('\n'));
console.log('applied:', applied);
