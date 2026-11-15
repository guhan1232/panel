// 修复 fixports 两处问题：丢冒号（port+"80" → port+":80"）+ 重复应用（180908090）
// 策略：把所有 port+"NNN"（无冒号）规范成 port+":NNN"；重复应用产生的 port+"80908090" 等按已知端口表反向修复。
const fs = require('fs');
const p = 'internal/modules/appstore/appstore.go';
let s = fs.readFileSync(p, 'utf8');

// 已知模板端口集合（含 /tcp 变体）
const known = ['80', '6379', '3000', '8080', '8888', '3000/tcp', '8090', '5432', '27017', '11211', '9443', '3001', '9443'];

// 1) 修重复应用：形如 port+"X" 其中 X 以已知端口结尾但前面还有数字 → 取结尾已知端口
//    例：port+"80908090" → port+":8090"（halo 8090）；port+"80" 正常
s = s.replace(/port\+"(\d+)(\/tcp)?"/g, (m, digits, tcp) => {
  for (const k of known.sort((a, b) => b.length - a.length)) {
    const kd = k.replace('/tcp', '');
    if (digits === kd) return `port+":${k}"`;
    if (digits.endsWith(kd)) return `port+":${kd}${tcp ? '/tcp' : ''}"`;
  }
  return `port+":${digits}${tcp ? '/tcp' : ''}"`;
});
// rabbitmq 的 amqp/mgmt 重复应用同理
s = s.replace(/amqp\+"(\d+)"/g, (m, d) => d === '5672' ? 'amqp+":5672"' : 'amqp+":5672"');
s = s.replace(/mgmt\+"(\d+)"/g, (m, d) => d === '15672' ? 'mgmt+":15672"' : 'mgmt+":15672"');

fs.writeFileSync(p, s);
console.log('done');
