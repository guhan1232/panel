// 编辑器语言定义：识别规则 + 分词器参数。全部自研，不依赖任何编辑器库。

export type TokKind =
  | 'comment' | 'string' | 'number' | 'keyword' | 'builtin' | 'type' | 'function'
  | 'property' | 'variable' | 'constant' | 'meta' | 'tag' | 'attr' | 'punctuation'
  | 'heading' | 'strong' | 'emphasis' | 'link' | 'inserted' | 'deleted' | 'invalid'

export interface StringSpec {
  q: string
  triple?: boolean
  multiline?: boolean
  escape?: boolean
}

export type ScannerKind = 'generic' | 'html' | 'markdown' | 'yaml' | 'ini' | 'diff'

export interface LangSpec {
  id: string
  name: string
  scanner: ScannerKind
  lineComments?: string[]
  blockComments?: [string, string][]
  strings?: StringSpec[]
  keywords?: string[]
  builtins?: string[]
  types?: string[]
  constants?: string[]
  /** 标识符额外允许的字符（追加在 [A-Za-z0-9_$] 之后） */
  identExtra?: string
  varPrefixes?: string[]
  decorator?: string
  preprocessor?: string
  caseInsensitive?: boolean
  numberUnits?: boolean
  /** CSS 风格：{} 内 ident: 视为属性，.cls/#id 视为选择器，#hex 视为颜色 */
  cssLike?: boolean
  /** JSON 风格：后跟冒号的字符串视为属性名 */
  jsonKeys?: boolean
  /** 大纲提取正则，第一个捕获组为符号名 */
  outline?: RegExp[]
  sub?: { script?: LangSpec; style?: LangSpec }
}

const words = (s: string) => s.trim().split(/\s+/)

const C_STRINGS: StringSpec[] = [{ q: '"' }, { q: "'" }]
const JS_STRINGS: StringSpec[] = [{ q: '"' }, { q: "'" }, { q: '`', multiline: true }]
const PY_STRINGS: StringSpec[] = [
  { q: '"' }, { q: "'" },
  { q: '"', triple: true, multiline: true },
  { q: "'", triple: true, multiline: true }
]

const jsOutline = [
  /^\s*(?:export\s+)?(?:default\s+)?(?:async\s+)?function\s*\*?\s*([A-Za-z_$][\w$]*)/,
  /^\s*(?:export\s+)?(?:default\s+)?(?:abstract\s+)?class\s+([A-Za-z_$][\w$]*)/,
  /^\s*(?:export\s+)?(?:declare\s+)?(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=\s*(?:async\s*)?(?:\(|function)/,
  /^\s*(?:export\s+)?(?:interface|type|enum|namespace)\s+([A-Za-z_$][\w$]*)/
]

const pyOutline = [
  /^\s*(?:async\s+)?def\s+([A-Za-z_]\w*)/,
  /^\s*class\s+([A-Za-z_]\w*)/
]

const goOutline = [
  /^\s*func\s+(?:\([^)]*\)\s*)?([A-Za-z_]\w*)/,
  /^\s*type\s+([A-Za-z_]\w*)/
]

const cOutline = [
  /^\s*(?:template\s*<[^>]*>\s*)?(?:class|struct|interface|enum|union|namespace)\s+([A-Za-z_]\w*)/,
  /^\s*(?:static\s+|inline\s+|virtual\s+|explicit\s+|constexpr\s+)*[A-Za-z_][\w:<>*&\s]*\s([A-Za-z_]\w*)\s*\([^;]*\)\s*(?:const\s*)?\{/
]

const javaOutline = [
  /^\s*(?:public\s+|private\s+|protected\s+|static\s+|final\s+|abstract\s+)*(?:class|interface|enum|record)\s+([A-Za-z_]\w*)/,
  /^\s*(?:public\s+|private\s+|protected\s+|static\s+|final\s+|synchronized\s+|native\s+)*[\w<>\[\],.]+\s+([A-Za-z_]\w*)\s*\([^;]*\)\s*(?:throws [\w,.\s]+)?\{/
]

const rustOutline = [
  /^\s*(?:pub(?:\([^)]*\))?\s+)?(?:async\s+)?fn\s+([A-Za-z_]\w*)/,
  /^\s*(?:pub(?:\([^)]*\))?\s+)?(?:struct|enum|trait|union|mod)\s+([A-Za-z_]\w*)/
]

const phpOutline = [
  /^\s*(?:(?:final|abstract)\s+)?class\s+([A-Za-z_]\w*)/,
  /^\s*(?:(?:public|private|protected|static|final|abstract)\s+)*function\s+([A-Za-z_]\w*)/
]

const shellOutline = [/^\s*(?:function\s+)?([A-Za-z_][\w-]*)\s*\(\s*\)/]

const yamlOutline = [/^(\s*)([^\s#:][^:#]*):\s*(?:$|[^:])/]

const mdOutline = [/^\s{0,3}(#{1,6})\s+(.+?)\s*#*\s*$/]

const nginxOutline = [/^\s*(server|location|upstream|http|events|map|geo|if)\b/]

const dockerOutline = [/^\s*(FROM|RUN|CMD|ENTRYPOINT|COPY|ADD|ENV|ARG|LABEL|EXPOSE|VOLUME|USER|WORKDIR)\b/i]

const LUA: LangSpec = {
  id: 'lua', name: 'Lua', scanner: 'generic',
  lineComments: ['--'],
  strings: [{ q: '"' }, { q: "'" }, { q: '[[', multiline: true, escape: false }],
  keywords: words('and break do else elseif end false for function goto if in local nil not or repeat return then true until while'),
  builtins: words('print require ipairs pairs tonumber tostring type pcall xpcall error assert table string math os io select setmetatable getmetatable rawget rawset unpack next'),
  outline: [/^\s*(?:local\s+)?function\s+([A-Za-z_][\w.:]*)/, /^\s*(?:local\s+)?([A-Za-z_]\w*)\s*=\s*function/]
}

const JS: LangSpec = {
  id: 'javascript', name: 'JavaScript', scanner: 'generic',
  lineComments: ['//'], blockComments: [['/*', '*/']],
  strings: JS_STRINGS,
  keywords: words('break case catch class const continue debugger default delete do else export extends finally for function if import in instanceof new return super switch this throw try typeof var void while with yield let static async await of get set from as'),
  builtins: words('console window document JSON Math Object Array String Number Boolean Promise Map Set WeakMap WeakSet Symbol Reflect globalThis process require module exports Buffer setTimeout setInterval clearTimeout clearInterval fetch URL localStorage sessionStorage navigator alert confirm prompt'),
  constants: words('true false null undefined NaN Infinity'),
  outline: jsOutline
}

const TS: LangSpec = {
  id: 'typescript', name: 'TypeScript', scanner: 'generic',
  lineComments: ['//'], blockComments: [['/*', '*/']],
  strings: JS_STRINGS,
  keywords: words('break case catch class const continue debugger default delete do else export extends finally for function if import in instanceof new return super switch this throw try typeof var void while with yield let static async await of get set from as declare interface type enum namespace readonly public private protected abstract implements override satisfies keyof infer is asserts unique'),
  builtins: words('console window document JSON Math Object Array String Number Boolean Promise Map Set WeakMap WeakSet Symbol Reflect globalThis process require module exports Buffer setTimeout setInterval clearTimeout clearInterval fetch URL localStorage sessionStorage navigator Partial Required Readonly Record Pick Omit Exclude Extract NonNullable ReturnType Parameters Awaited'),
  types: words('any boolean number string symbol void never unknown object bigint'),
  constants: words('true false null undefined NaN Infinity'),
  decorator: '@',
  outline: jsOutline
}

const JSON: LangSpec = {
  id: 'json', name: 'JSON', scanner: 'generic',
  strings: [{ q: '"' }],
  constants: words('true false null'),
  jsonKeys: true
}

const PY: LangSpec = {
  id: 'python', name: 'Python', scanner: 'generic',
  lineComments: ['#'],
  strings: PY_STRINGS,
  keywords: words('and as assert async await break class continue def del elif else except finally for from global if import in is lambda nonlocal not or pass raise return try while with yield match case'),
  builtins: words('print len range str int float bool list dict set tuple frozenset bytes bytearray open type isinstance issubclass getattr setattr hasattr dir vars id hash repr format sorted reversed enumerate zip map filter sum min max abs round any all super object self cls input iter next callable'),
  constants: words('True False None NotImplemented Ellipsis __name__ __main__ __file__ __doc__'),
  decorator: '@',
  outline: pyOutline
}

const GO: LangSpec = {
  id: 'go', name: 'Go', scanner: 'generic',
  lineComments: ['//'], blockComments: [['/*', '*/']],
  strings: [{ q: '"' }, { q: '`', multiline: true, escape: false }, { q: "'" }],
  keywords: words('break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var'),
  builtins: words('append cap close copy delete len make new panic print println recover error complex real imag min max clear'),
  types: words('bool byte rune string error int int8 int16 int32 int64 uint uint8 uint16 uint32 uint64 uintptr float32 float64 complex64 complex128 any'),
  constants: words('true false nil iota'),
  outline: goOutline
}

const RUST: LangSpec = {
  id: 'rust', name: 'Rust', scanner: 'generic',
  lineComments: ['//'], blockComments: [['/*', '*/']],
  strings: [{ q: '"' }, { q: "'" }],
  keywords: words('as async await break const continue crate dyn else enum extern fn for if impl in let loop match mod move mut pub ref return self Self static struct super trait type unsafe use where while'),
  builtins: words('println print vec format panic assert assert_eq todo unimplemented Some None Ok Err String Vec Box Option Result HashMap HashSet'),
  types: words('u8 u16 u32 u64 u128 usize i8 i16 i32 i64 i128 isize f32 f64 bool char str'),
  constants: words('true false'),
  decorator: '#',
  outline: rustOutline
}

const JAVA: LangSpec = {
  id: 'java', name: 'Java', scanner: 'generic',
  lineComments: ['//'], blockComments: [['/*', '*/']],
  strings: C_STRINGS,
  keywords: words('abstract assert break case catch class const continue default do else enum extends final finally for goto if implements import instanceof interface native new package private protected public return static strictfp super switch synchronized this throw throws transient try var record sealed permits yield'),
  builtins: words('System String Integer Long Double Float Boolean Character Object List Map Set ArrayList HashMap HashSet Math Exception RuntimeException Thread Runnable Optional Stream'),
  types: words('int long short byte char float double boolean void'),
  constants: words('true false null'),
  decorator: '@',
  outline: javaOutline
}

const CPP: LangSpec = {
  id: 'cpp', name: 'C/C++', scanner: 'generic',
  lineComments: ['//'], blockComments: [['/*', '*/']],
  strings: [{ q: '"' }, { q: "'" }],
  keywords: words('break case const continue default do else enum extern for goto if inline register restrict return sizeof static struct switch typedef union volatile while class namespace template typename using new delete this public private protected virtual override final friend operator throw try catch constexpr consteval constinit mutable explicit static_cast dynamic_cast reinterpret_cast const_cast concept requires co_await co_return co_yield'),
  builtins: words('printf scanf sprintf snprintf malloc calloc realloc free memcpy memmove memset strlen strcmp strcpy strncpy exit abort assert std'),
  types: words('void char short int long float double signed unsigned bool wchar_t char8_t char16_t char32_t auto decltype size_t string vector map set unordered_map unordered_set pair tuple shared_ptr unique_ptr'),
  constants: words('true false NULL nullptr'),
  preprocessor: '#',
  outline: cOutline
}

const PHP: LangSpec = {
  id: 'php', name: 'PHP', scanner: 'generic',
  lineComments: ['//', '#'], blockComments: [['/*', '*/']],
  strings: [{ q: '"', multiline: true }, { q: "'", multiline: true }],
  keywords: words('abstract and array as break callable case catch class clone const continue declare default do echo else elseif empty enddeclare endfor endforeach endif endswitch endwhile extends final finally fn for foreach function global goto if implements include include_once instanceof insteadof interface isset list match namespace new or print private protected public require require_once return static switch throw trait try unset use var while xor yield'),
  builtins: words('count strlen str_replace explode implode array_map array_filter array_merge var_dump print_r die exit json_encode json_decode file_get_contents file_put_contents sprintf number_format'),
  constants: words('true false null TRUE FALSE NULL'),
  varPrefixes: ['$'],
  outline: phpOutline
}

const SQL: LangSpec = {
  id: 'sql', name: 'SQL', scanner: 'generic',
  lineComments: ['--'], blockComments: [['/*', '*/']],
  strings: C_STRINGS,
  keywords: words('select from where insert update delete create table drop alter index view join inner left right full outer cross on group by order having limit offset union all distinct as into values set and or not null is in between like ilike exists case when then else end primary key foreign references constraint default unique check with cascade begin commit rollback transaction grant revoke truncate explain returning'),
  builtins: words('count sum avg min max coalesce nullif cast convert now current_date current_timestamp current_user length upper lower substr trim round abs ifnull group_concat row_number rank dense_rank over partition'),
  types: words('int integer bigint smallint decimal numeric float double real char varchar text date time timestamp datetime boolean blob json jsonb uuid serial'),
  constants: words('true false null'),
  caseInsensitive: true,
  outline: [/^\s*create\s+(?:or\s+replace\s+)?(?:table|view|index|function|procedure|trigger)\s+(?:if\s+not\s+exists\s+)?([\w."`]+)/i]
}

const CSS: LangSpec = {
  id: 'css', name: 'CSS', scanner: 'generic',
  blockComments: [['/*', '*/']],
  strings: C_STRINGS,
  keywords: words('media supports import charset keyframes font-face page layer container property counter-style'),
  builtins: words('var calc env clamp min max rgb rgba hsl hsla url attr counter counters linear-gradient radial-gradient repeating-linear-gradient repeating-radial-gradient'),
  constants: words('inherit initial unset revert revert-layer auto none normal transparent currentColor important'),
  numberUnits: true,
  cssLike: true,
  decorator: '@',
  outline: [/^\s*([.#][\w-]+|@[\w-]+|:[\w-]+)\s*[,{]/]
}

const SCSS: LangSpec = {
  id: 'scss', name: 'SCSS', scanner: 'generic',
  lineComments: ['//'], blockComments: [['/*', '*/']],
  strings: C_STRINGS,
  keywords: words('media supports import charset keyframes font-face page layer container include mixin extend use forward if else each for while function return content'),
  builtins: words('var calc env clamp min max rgb rgba hsl hsla url attr map-get map-merge nth length join append'),
  constants: words('inherit initial unset revert auto none normal transparent currentColor important true false null'),
  numberUnits: true,
  cssLike: true,
  varPrefixes: ['$'],
  decorator: '@',
  outline: [/^\s*([.#&][\w-]+|@[\w-]+)\s*[,{]/]
}

const NGINX: LangSpec = {
  id: 'nginx', name: 'Nginx', scanner: 'generic',
  lineComments: ['#'],
  strings: C_STRINGS,
  keywords: words('server location upstream http events include if else return rewrite break last permanent redirect proxy_pass root index try_files fastcgi_pass fastcgi_param fastcgi_index listen server_name access_log error_log client_max_body_size client_body_buffer_size add_header set map geo ssl_certificate ssl_certificate_key ssl_protocols ssl_ciphers proxy_set_header proxy_read_timeout proxy_connect_timeout expires deny allow autoindex gzip gzip_types rewrite_log internal default_type sendfile keepalive_timeout'),
  constants: words('on off any all'),
  varPrefixes: ['$'],
  numberUnits: true,
  outline: nginxOutline
}

const SHELL: LangSpec = {
  id: 'shell', name: 'Shell', scanner: 'generic',
  lineComments: ['#'],
  strings: [{ q: '"' }, { q: "'", escape: false }],
  keywords: words('if then else elif fi for while until do done case esac function in select time coproc'),
  builtins: words('echo printf read cd pwd export unset set shift source eval exec test exit return local declare typeset readonly trap alias unalias getopts sleep kill wait jobs bg fg'),
  constants: words('true false'),
  varPrefixes: ['$'],
  outline: shellOutline
}

const POWERSHELL: LangSpec = {
  id: 'powershell', name: 'PowerShell', scanner: 'generic',
  lineComments: ['#'], blockComments: [['<#', '#>']],
  strings: [{ q: '"' }, { q: "'", escape: false }],
  keywords: words('if else elseif switch foreach for while do until break continue return function param begin process end filter class try catch finally throw trap exit using'),
  builtins: words('Write-Host Write-Output Write-Error Write-Warning Get-ChildItem Get-Content Set-Content Add-Content New-Item Remove-Item Copy-Item Move-Item Test-Path Invoke-Expression Invoke-WebRequest Select-Object Where-Object ForEach-Object Sort-Object Measure-Object Group-Object ConvertTo-Json ConvertFrom-Json Join-Path Split-Path Resolve-Path Get-Command Get-Help Start-Process Stop-Process'),
  constants: words('true false null'),
  varPrefixes: ['$'],
  caseInsensitive: true,
  outline: [/^\s*(?:function|filter|class)\s+([A-Za-z_][\w-]*)/i]
}

const PERL: LangSpec = {
  id: 'perl', name: 'Perl', scanner: 'generic',
  lineComments: ['#'],
  strings: [{ q: '"' }, { q: "'", escape: false }],
  keywords: words('my our local sub if elsif else unless while until for foreach do last next redo return package use require no bless ref defined undef qw qq qx q'),
  builtins: words('print printf push pop shift unshift splice keys values each exists delete join split sort reverse chomp chop length substr index rindex uc lc die warn open close'),
  constants: words('undef'),
  varPrefixes: ['$', '@', '%'],
  outline: [/^\s*sub\s+([A-Za-z_]\w*)/, /^\s*package\s+([\w:]+)/]
}

const RUBY: LangSpec = {
  id: 'ruby', name: 'Ruby', scanner: 'generic',
  lineComments: ['#'],
  strings: [{ q: '"', multiline: true }, { q: "'", multiline: true }],
  keywords: words('def class module end if elsif else unless while until for in do return break next yield begin rescue ensure raise require require_relative attr_accessor attr_reader attr_writer include extend private public protected and or not then case when lambda proc'),
  builtins: words('puts print p gets new initialize to_s to_i to_f each map select reject reduce freeze frozen? nil? empty? size length'),
  constants: words('nil true false self __FILE__ __LINE__'),
  varPrefixes: ['@', '$'],
  outline: [/^\s*(?:def|class|module)\s+([A-Za-z_]\w*[!?=]?)/]
}

const DOCKERFILE: LangSpec = {
  id: 'dockerfile', name: 'Dockerfile', scanner: 'generic',
  lineComments: ['#'],
  strings: C_STRINGS,
  keywords: words('FROM RUN CMD LABEL MAINTAINER EXPOSE ENV ADD COPY ENTRYPOINT VOLUME USER WORKDIR ARG ONBUILD STOPSIGNAL HEALTHCHECK SHELL AS'),
  constants: words('true false'),
  varPrefixes: ['$'],
  caseInsensitive: true,
  outline: dockerOutline
}

const INI: LangSpec = { id: 'ini', name: 'INI', scanner: 'ini' }
const TOML: LangSpec = { id: 'toml', name: 'TOML', scanner: 'ini' }
const PROPERTIES: LangSpec = { id: 'properties', name: 'Properties', scanner: 'ini' }

const MARKDOWN: LangSpec = { id: 'markdown', name: 'Markdown', scanner: 'markdown', outline: mdOutline }
const YAML: LangSpec = { id: 'yaml', name: 'YAML', scanner: 'yaml', outline: yamlOutline }
const DIFF: LangSpec = { id: 'diff', name: 'Diff', scanner: 'diff' }
const PLAIN: LangSpec = { id: 'plain', name: '纯文本', scanner: 'generic' }

const HTML: LangSpec = {
  id: 'html', name: 'HTML', scanner: 'html',
  sub: { script: JS, style: CSS }
}
const XML: LangSpec = { id: 'xml', name: 'XML', scanner: 'html', sub: { style: CSS } }
const VUE: LangSpec = { id: 'vue', name: 'Vue', scanner: 'html', sub: { script: TS, style: SCSS } }

export const LANGS: Record<string, LangSpec> = {
  javascript: JS, typescript: TS, json: JSON, python: PY, go: GO, rust: RUST, java: JAVA,
  cpp: CPP, php: PHP, sql: SQL, css: CSS, scss: SCSS, nginx: NGINX, shell: SHELL,
  powershell: POWERSHELL, perl: PERL, ruby: RUBY, lua: LUA, dockerfile: DOCKERFILE,
  ini: INI, toml: TOML, properties: PROPERTIES, markdown: MARKDOWN, yaml: YAML,
  diff: DIFF, html: HTML, xml: XML, vue: VUE, plain: PLAIN
}

const BY_EXT: Record<string, string> = {
  js: 'javascript', mjs: 'javascript', cjs: 'javascript', jsx: 'javascript',
  ts: 'typescript', tsx: 'typescript', mts: 'typescript', cts: 'typescript',
  json: 'json', json5: 'json',
  py: 'python', pyw: 'python', pyi: 'python',
  go: 'go', rs: 'rust', java: 'java', kt: 'java', kts: 'java', scala: 'java',
  c: 'cpp', h: 'cpp', cc: 'cpp', cpp: 'cpp', cxx: 'cpp', hpp: 'cpp', hh: 'cpp', cs: 'cpp',
  php: 'php', phtml: 'php',
  sql: 'sql', mysql: 'sql', pgsql: 'sql',
  css: 'css', scss: 'scss', sass: 'scss', less: 'scss',
  conf: 'nginx', nginx: 'nginx',
  sh: 'shell', bash: 'shell', zsh: 'shell', ksh: 'shell', bashrc: 'shell', profile: 'shell',
  ps1: 'powershell', psm1: 'powershell',
  pl: 'perl', pm: 'perl', rb: 'ruby', lua: 'lua',
  ini: 'ini', cfg: 'ini', conf_ini: 'ini', properties: 'properties', env: 'properties',
  toml: 'toml',
  md: 'markdown', markdown: 'markdown', mdx: 'markdown',
  yml: 'yaml', yaml: 'yaml',
  diff: 'diff', patch: 'diff',
  html: 'html', htm: 'html', vue: 'vue', svelte: 'html',
  xml: 'xml', svg: 'xml', xsl: 'xml', plist: 'xml'
}

const BY_NAME: Record<string, string> = {
  dockerfile: 'dockerfile', containerfile: 'dockerfile',
  makefile: 'plain', license: 'plain', readme: 'markdown',
  'nginx.conf': 'nginx', '.gitignore': 'plain', '.env': 'properties',
  '.bashrc': 'shell', '.zshrc': 'shell', '.profile': 'shell'
}

export function detectLang(name: string): LangSpec {
  const lower = name.toLowerCase()
  const base = lower.slice(lower.lastIndexOf('/') + 1)
  const byName = BY_NAME[base] ?? BY_NAME[base.replace(/^\./, '')]
  if (byName) return LANGS[byName] ?? PLAIN
  const i = base.lastIndexOf('.')
  const ext = i > 0 ? base.slice(i + 1) : ''
  return LANGS[BY_EXT[ext] ?? ''] ?? PLAIN
}

export function langName(name: string): string {
  return detectLang(name).name
}
