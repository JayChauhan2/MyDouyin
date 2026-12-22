// api.ts — 小红书 Web API 客户端：会话引导、签名请求、错误与风控映射。
// 端点依据 docs/xhs-web-signing-spec.md §7。

import {
  Bytes, utf8, b64StdDecode, bytesToHex,
  randBytes,
  x25519PublicKey, x25519, aes256GcmDecrypt,
  desEcbEncryptZeroPad, b64Std, atobLatin1, btoaLatin1,
} from "./crypto";
import {
  SIGN_VERSION, APP_ID, DEFAULT_WEB_BUILD, LOGIN_ENV,
  buildXs, buildXsCommon, buildTraceHeaders, xyDirection,
  generateA1, webIdOf, buildB1, buildRapParam, buildXyw,
  rapRequired, WebSsk,
  DES_KEY_STR,
} from "./sign";
import { runScriptingProgram } from "./websectiga";

declare const host: {
  config(): { baseUrl: string; proxyUrl: string; direct: boolean };
  md5Hex(message: string): string;
  randomHex(numBytes: number): string;
  nowMillis(): number;
  kvGet(key: string): string | undefined;
  kvSet(key: string, value: string | null | undefined): void;
  getCookieHeader(rawUrl: string): string;
  importCookie(rawCookie: string, targetUrl?: string): void;
  clearCookies(): void;
};

export const EDITH = "https://edith.xiaohongshu.com";
export const SO = "https://so.xiaohongshu.com";
export const AS = "https://as.xiaohongshu.com";
export const WWW = "https://www.xiaohongshu.com";
export const PAGES = "https://pages.xiaohongshu.com";
export const IMAGE_REFERER = "https://www.xiaohongshu.com/";

// 测试/伴侣代理：RuntimeConfig.BaseURL 为自定义端点时所有 API 域名改走它。
export function apiBase(preferred: string): string {
  const b = (host.config().baseUrl || "").trim().replace(/\/+$/, "");
  // manifest 默认 baseUrl=EDITH：只是 EDITH 别名，不能覆盖安全域（AS/WWW/PAGES）；
  // 非默认 baseUrl（测试 mock）对所有域生效。
  if (!b || b === EDITH) return preferred;
  return b;
}

export const UA =
  "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/155.0.0.0 Safari/537.36";
// 上游 reference_profile.release.secChUa（Chrome 155 实抓顺序）
export const UA_SEC_CH =
  '"Google Chrome";v="155", "Chromium";v="155", "Not(A:Brand";v="24"';
export const ACCEPT_LANGUAGE_LOGIN = "zh-CN,zh;q=0.9";
export const ACCEPT_LANGUAGE_BIZ = "zh-CN,zh;q=0.9,en;q=0.8,zh-TW;q=0.7,ja;q=0.6";

// ---------- kv 状态 ----------

const K_A1 = "sess_a1";
const K_LOADTS = "sess_loadts";
const K_SEQ = "sess_seq";
const K_SIGN_COUNT = "sess_sign_count";
const K_WEB_BUILD = "sess_web_build";
const K_DSL = "sess_dsl";
const K_DSL_TS = "sess_dsl_ts";
const K_DSLLT = "sess_dsllt";
const K_B1 = "sess_b1";
const K_GID = "sess_gid";
const K_WEBSSK = "sess_webssk"; // hex(secret)
const K_USER_ID = "sess_user_id";
const K_NICKNAME = "sess_nickname";
const K_PRIV = "sess_ecdh_priv"; // hex(32B)
const K_ABID = "sess_ab_request_id";
const K_TIGA_TS = "sess_tiga_ts";       // last_tiga_update_time
const K_WEBPROFILE_OK = "sess_wp_ok";   // webprofile 已上报
const K_LOGIN_B1 = "sess_login_b1";     // 登录链专用 b1（login profile）
const K_FP_READY = "sess_fp_ready";     // fingerprint_ready 显式标记

function kvGet(k: string): string | undefined {
  return host.kvGet(k);
}
function kvSet(k: string, v: string | null | undefined): void {
  host.kvSet(k, v);
}
function kvGetNum(k: string, def = 0): number {
  const v = kvGet(k);
  const n = v === undefined ? NaN : Number(v);
  return Number.isFinite(n) ? n : def;
}
function kvInc(k: string): number {
  const n = kvGetNum(k) + 1;
  kvSet(k, String(n));
  return n;
}

export interface Session {
  a1: string;
  loadts: number;
  webBuild: string;
  gidReady: boolean;
}

// ---------- cookie 辅助 ----------

// 从 host cookie jar 取指定域 cookie 值（getCookieHeader 返回 "k=v; k2=v2"）
export function cookieVal(url: string, name: string): string | undefined {
  const hdr = host.getCookieHeader(url) || "";
  for (const part of hdr.split(";")) {
    const i = part.indexOf("=");
    if (i < 0) continue;
    if (part.slice(0, i).trim() === name) {
      return part.slice(i + 1).trim();
    }
  }
  return undefined;
}

function setCookieKV(name: string, value: string, targetUrl: string): void {
  if (!value) return;
  host.importCookie(`${name}=${value}`, targetUrl);
}

// 响应体里的 session（activate 访客 / 扫码登录）。服务端已用 Set-Cookie 写过同值就不动；
// 否则每个业务域都换成它，连同 .xiaohongshu.com 上的旧 web_session 一起替掉。
function setWebSession(session: string): void {
  if (!session) return;
  const sent = (host.getCookieHeader(apiBase(EDITH)) || "").split(";")
    .map((s) => s.trim()).filter((s) => s.startsWith("web_session="));
  if (sent.length > 0 && sent.every((s) => s === "web_session=" + session)) return;
  for (const target of [EDITH, SO, WWW, AS]) {
    setCookieKV("web_session", session, apiBase(target));
  }
}

// 响应的每条 Set-Cookie。Headers.getSetCookie 存在时使用；退化用 get("set-cookie")
// 按逗号拆（expires 里的逗号粗略并回）。
function setCookieList(headers: Headers): string[] {
  const anyHeaders = headers as unknown as { getSetCookie?: () => string[] };
  if (typeof anyHeaders.getSetCookie === "function") {
    return anyHeaders.getSetCookie() || [];
  }
  const sc = headers.get("set-cookie");
  return sc ? sc.split(/,(?=\s*[^;,=]+=[^;,]+)/) : [];
}

// 响应用 Set-Cookie 下发的 name 的值，没下发是 ""。
function setCookieValue(headers: Headers, name: string): string {
  for (const raw of setCookieList(headers)) {
    const pair = raw.split(";")[0];
    const i = pair.indexOf("=");
    if (i > 0 && pair.slice(0, i).trim() === name) return pair.slice(i + 1).trim();
  }
  return "";
}

// 宿主 cookie jar 已按 Set-Cookie 的 Domain/Expires 记下响应 cookie；这里只同步 kv，
// 不再另存一份 host-only 副本（两份作用域不同的同名 cookie 会一起发出）。
function parseSetCookie(headers: Headers): void {
  for (const raw of setCookieList(headers)) {
    const seg = raw.split(";");
    const pair = seg[0];
    const i = pair.indexOf("=");
    if (i < 0) continue;
    const name = pair.slice(0, i).trim();
    const value = pair.slice(i + 1).trim();
    if (!name) continue;
    if (name === "gid") kvSet(K_GID, value);
    if (name === "loadts") {
      // 不回写：loadts 是页面加载时刻，不用 set-cookie 覆盖会话值
    }
    if (name === "abRequestId") kvSet(K_ABID, value);
    if (name === "web_session") {
      // 会话切换/登出后清理网络态
    }
    if (name === "webBuild") kvSet(K_WEB_BUILD, value);
  }
}

// ---------- 会话引导 ----------

function uniqueTargetBases(): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const target of [EDITH, SO, WWW, AS]) {
    const base = apiBase(target);
    if (!seen.has(base)) {
      seen.add(base);
      out.push(base);
    }
  }
  return out;
}

export function currentA1(): string {
  let a1 = (kvGet(K_A1) || "").trim();
  if (a1.length >= 40) return a1;
  // 已导入 cookie 的优先
  const fromJar = cookieVal(apiBase(EDITH), "a1") || cookieVal(apiBase(WWW), "a1");
  if (fromJar && fromJar.length >= 40) {
    kvSet(K_A1, fromJar);
    for (const base of uniqueTargetBases()) {
      if (!cookieVal(base, "a1")) setCookieKV("a1", fromJar, base);
      if (!cookieVal(base, "webId")) setCookieKV("webId", webIdOf(fromJar), base);
    }
    return fromJar;
  }
  a1 = generateA1();
  kvSet(K_A1, a1);
  const wid = webIdOf(a1);
  for (const base of uniqueTargetBases()) {
    setCookieKV("a1", a1, base);
    setCookieKV("webId", wid, base);
  }
  return a1;
}

function currentLoadts(): number {
  let ts = kvGetNum(K_LOADTS);
  if (!ts) {
    const fromJar = Number(cookieVal(apiBase(EDITH), "loadts") || "0");
    ts = Number.isFinite(fromJar) && fromJar > 0 ? fromJar : kvGetNum(K_LOADTS);
  }
  if (!ts) {
    ts = Date.now();
    kvSet(K_LOADTS, String(ts));
  }
  return ts;
}

function currentWebBuild(): string {
  return kvGet(K_WEB_BUILD) || cookieVal(apiBase(EDITH), "webBuild") || DEFAULT_WEB_BUILD;
}

export function gidReady(): boolean {
  return !!(kvGet(K_GID) || cookieVal(apiBase(EDITH), "gid") || cookieVal(WWW, "gid"));
}

// fingerprint_ready：上游由 gid 或 activate/webprofile 显式推进；
// activate 成功拿到 ssk 后上游 mark_fingerprint_ready(True)。
function fingerprintReady(): boolean {
  return gidReady() || kvGet(K_FP_READY) === "1" || !!getWebSsk();
}

// _dsn：websectiga 装好后服务端写 "a3"；此前浏览器为 "nop"（tail = MD5(url) ⊕ vKey）。
function deviceTag(): string {
  return kvGet(K_TIGA_TS) ? "a3" : "nop";
}

function getWebSsk(): WebSsk | null {
  const hex = kvGet(K_WEBSSK);
  if (!hex || hex.length < 64) return null;
  const b: Bytes = [];
  for (let i = 0; i + 1 < hex.length; i += 2) b.push(parseInt(hex.slice(i, i + 2), 16) & 0xff);
  return { secret: b };
}

// dslPair：上游 profile.dsl_pair —— last_tiga_update_time 未写（冷链）时
// 为 "null;<_dsl>"，否则 "<dsllt>;<_dsl>"。_dsl 缺失时退化放当前时间戳。
function dslPairOf(now: number): string {
  let dsl = kvGet(K_DSL) || "";
  if (!dsl) {
    dsl = String(now);
    kvSet(K_DSL, dsl);
  }
  const dsllt = kvGet(K_TIGA_TS) ? (kvGetNum(K_DSLLT) || now) : 0;
  return `${dsllt ? dsllt : "null"};${dsl}`;
}

// 登录链 b1（login profile；上游 profile_name='login'，缓存复用）
function loginB1Value(): string | null {
  let b1 = kvGet(K_LOGIN_B1);
  if (!b1) {
    try {
      b1 = buildB1({ timeOriginMs: currentLoadts() + (-2618.8), profile: "login" });
      kvSet(K_LOGIN_B1, b1);
    } catch {
      b1 = null;
    }
  }
  return b1;
}

// 业务请求 b1：指纹就绪前不采集（上游 webprofile 之后才有 x8 快照语义；
// 业务签名侧直接生成一次并缓存）。
function businessB1(): string | null {
  if (!fingerprintReady()) return null;
  let b1 = kvGet(K_B1);
  if (!b1) {
    try {
      b1 = buildB1({ timeOriginMs: currentLoadts() + (-2618.8), profile: "active" });
      kvSet(K_B1, b1);
    } catch {
      b1 = null;
    }
  }
  return b1;
}

function resolveTier(api: string): { tier: string; envConst?: number; envFpTail?: number[] } {
  const le = LOGIN_ENV[api];
  if (le) return { tier: le.tier, envConst: le.envConst, envFpTail: le.tail };
  if (api.startsWith("/api/sec/") || api.startsWith("/api/redcaptcha/")) {
    return { tier: "0201" };
  }
  if (fingerprintReady()) return { tier: "0301" };
  return { tier: "0101" };
}

// ---------- 签名头 ----------

export interface SignHeaders {
  "x-s": string;
  "x-t": string;
  "x-s-common": string;
  "x-b3-traceid": string;
  "x-xray-traceid": string;
  "x-rap-param"?: string;
  "xy-direction"?: string;
}

export function signHeaders(
  api: string,
  data: unknown,
  fullUrl: string,
  userId?: string,
): SignHeaders {
  const a1 = currentA1();
  const loadts = currentLoadts();
  const seq = kvInc(K_SEQ);
  const signCount = kvInc(K_SIGN_COUNT);
  const tierSel = resolveTier(api);
  const dataStr = data === undefined || data === null ? "" : JSON.stringify(data);
  const s = buildXs(api, data, a1, loadts, seq, {
    tier: tierSel.tier,
    envConst: tierSel.envConst,
    envFpTail: tierSel.envFpTail,
    deviceTag: deviceTag(),
    webSsk: getWebSsk(),
  });
  const now = Date.now();
  const common = buildXsCommon({
    a1,
    webBuild: currentWebBuild(),
    b1: businessB1(),
    signCount,
    dslPair: dslPairOf(now),
  });
  const trace = buildTraceHeaders(seq);
  const out: SignHeaders = {
    "x-s": s.xS,
    "x-t": s.xT,
    "x-s-common": common,
    "x-b3-traceid": trace["x-b3-traceid"],
    "x-xray-traceid": trace["x-xray-traceid"],
  };
  if (rapRequired(api)) {
    out["x-rap-param"] = buildRapParam(api, dataStr);
  }
  // xy-direction 独立白名单（仅 homefeed/feed；上游缺失 userId 时写 "0"）
  if (api === "/api/sns/web/v1/homefeed" || api === "/api/sns/web/v1/feed") {
    const uid = userId || kvGet(K_USER_ID) || "";
    out["xy-direction"] = uid ? xyDirection(uid) : "0";
  }
  return out;
}

// ---------- 请求 ----------

export class ApiError extends Error {
  code: number;
  status: number;
  verify: boolean;
  constructor(msg: string, status: number, code: number, verify = false) {
    super(msg);
    this.status = status;
    this.code = code;
    this.verify = verify;
  }
}

// 业务域头模板（上游 PC_BUSINESS_SIGNED_* 字段集：无 sec-ch-ua 三件套；
// 顺序在 Go net/http 下按字母序发送，仅保证字段集与值精确）
function riskHeaders(url: string): Record<string, string> {
  return {
    Referer: IMAGE_REFERER,
    "User-Agent": UA,
    Accept: "application/json, text/plain, */*",
    "Accept-Language": ACCEPT_LANGUAGE_BIZ,
    "Accept-Encoding": "gzip, deflate, br",
    Origin: WWW,
    priority: "u=1, i",
    "sec-fetch-dest": "empty",
    "sec-fetch-mode": "cors",
    "sec-fetch-site": "same-site",
  };
}

// 安全域（as.xiaohongshu.com / redcaptcha / sem_sdk）头模板：
// 上游 PC_SECURITY/PC_SEM 头集（含 sec-ch-ua 三件套，login Accept-Language）。
function secHeaders(method: string): Record<string, string> {
  const h: Record<string, string> = {
    "sec-ch-ua-platform": '"Windows"',
    Referer: WWW + "/",
    "sec-ch-ua": UA_SEC_CH,
    "sec-ch-ua-mobile": "?0",
    "User-Agent": UA,
    Accept: "application/json, text/plain, */*",
    "Accept-Language": ACCEPT_LANGUAGE_LOGIN,
    Origin: WWW,
    priority: "u=1, i",
    "sec-fetch-dest": "empty",
    "sec-fetch-mode": "cors",
    "sec-fetch-site": "same-site",
  };
  if (method.toUpperCase() !== "GET") {
    h["Content-Type"] = "application/json;charset=UTF-8";
  }
  return h;
}

export interface FetchResult {
  status: number;
  text: string;
  headers: Headers;
  url: string; // 跟随跳转后的最终地址
}

// 冷启动安全链的请求都是尽力而为：某个域只收不回（被用户网络里的过滤拦掉）时，
// 等一次 CHAIN_TIMEOUT_MS 就记下它，本轮冷启动不再等它（#1098：as 域要等 6 次，
// 扫码二维码和首页都跟着超时）。
const CHAIN_TIMEOUT_MS = 6000;
const stalledHosts = new Set<string>();

async function rawFetch(
  method: string,
  url: string,
  headers: Record<string, string>,
  body?: string,
  chain = false,
): Promise<FetchResult> {
  const chainHost = chain ? new URL(url).host : "";
  if (chainHost && stalledHosts.has(chainHost)) throw new Error(`${chainHost} 没有响应`);
  const signal = chainHost ? AbortSignal.timeout(CHAIN_TIMEOUT_MS) : undefined;
  try {
    const resp = await fetch(url, {
      method,
      headers,
      body,
      redirect: "follow",
      signal,
    });
    parseSetCookie(resp.headers);
    const text = await resp.text();
    return { status: resp.status, text, headers: resp.headers, url: resp.url || url };
  } catch (e) {
    if (signal && signal.aborted) stalledHosts.add(chainHost);
    throw e;
  }
}

// 对 edith/so 业务域的签名请求；api 须为 path（自动接 host 前缀）。
export async function signedRequest(
  method: string,
  api: string,
  opts: {
    host?: string;           // EDITH / SO
    query?: Record<string, string | number | boolean>;
    data?: unknown;          // POST body（JSON）
    userId?: string;
    useXyw?: boolean;        // 强制 XYW_ 回退（遇 406）
  } = {},
): Promise<any> {
  const hostBase = apiBase(opts.host || EDITH);
  let apiLine = api;
  if (opts.query) {
    const qs: string[] = [];
    for (const [k, v] of Object.entries(opts.query)) {
      qs.push(`${encodeURIComponent(k)}=${encodeURIComponent(String(v))}`);
    }
    if (qs.length) apiLine += (api.includes("?") ? "&" : "?") + qs.join("&");
  }
  const url = hostBase + apiLine;
  const hdr = riskHeaders(url);
  const sign = signHeaders(apiLine, opts.data, url, opts.userId);
  if (opts.useXyw) {
    const dataStr = opts.data === undefined || opts.data === null ? "" : JSON.stringify(opts.data);
    hdr["x-s"] = buildXyw(apiLine, dataStr, currentA1());
    hdr["x-t"] = sign["x-t"];
  } else {
    hdr["x-s"] = sign["x-s"];
    hdr["x-t"] = sign["x-t"];
  }
  hdr["x-s-common"] = sign["x-s-common"];
  hdr["x-b3-traceid"] = sign["x-b3-traceid"];
  hdr["x-xray-traceid"] = sign["x-xray-traceid"];
  if (sign["x-rap-param"]) hdr["x-rap-param"] = sign["x-rap-param"];
  if (sign["xy-direction"]) hdr["xy-direction"] = sign["xy-direction"];
  if (method.toUpperCase() === "POST") {
    hdr["Content-Type"] = "application/json;charset=UTF-8";
  }
  // cookie 由 sessionStore 自动注入；显式确保 a1
  const jar = host.getCookieHeader(url);
  if (!jar.includes("a1=")) {
    hdr["Cookie"] = (jar ? jar + "; " : "") + "a1=" + currentA1();
  }

  const body = method.toUpperCase() === "GET" ? undefined
    : opts.data === undefined || opts.data === null ? undefined
    : JSON.stringify(opts.data);
  const res = await rawFetch(method, url, hdr, body);
  return parseApiResponse(api, res);
}

function parseApiResponse(api: string, res: FetchResult): any {
  const verifyType = res.headers.get("verifytype");
  const verifyUuid = res.headers.get("verifyuuid");
  if (res.status === 461 || res.status === 471 || verifyType) {
    throw new ApiError(
      `xhs: 触发人机验证（verifytype=${verifyType || res.status}）`,
      res.status, -100, true,
    );
  }
  let env: any = null;
  try {
    env = res.text ? JSON.parse(res.text) : null;
  } catch {
    env = null;
  }
  if (res.status === 406) {
    // XYS_ 被拒，可 XYW_ 回退
    throw new ApiError("xhs: sign rejected (406), retry with XYW", res.status, -406);
  }
  if (res.status === 429) {
    throw new ApiError("xhs: 请求过频 (429)", res.status, -429);
  }
  if (env && typeof env === "object") {
    const code = typeof env.code === "number" ? env.code : res.status === 200 ? 0 : -1;
    // code=1000 也是服务端成功码（search/recommend 等端点实测返回 1000）
    const ok = env.success !== false && (code === 0 || code === 1000);
    if (ok) {
      return env.data !== undefined ? env.data : env;
    }
    const msg = env.msg || env.message || `code=${code}`;
    // -510/-523 笔记状态错误（私密/删除）
    if (code === -510 || code === -523) {
      throw new ApiError(`xhs: ${msg}`, res.status, code);
    }
    throw new ApiError(`xhs: ${msg}（${api}）`, res.status, code, code === -100 || code === -1 && res.status === 461);
  }
  if (res.status >= 400) {
    throw new ApiError(`xhs: HTTP ${res.status}（${api}）`, res.status, -res.status);
  }
  return env;
}

// ---------- 登录/安全链签名请求 ----------

export interface LoginReqOpts {
  host?: string;             // EDITH / AS / PAGES / SO（默认 EDITH）
  query?: Record<string, string | number | boolean>;
  data?: unknown;            // POST JSON body（GET 传 undefined）
  mnsProfile?: string;       // LOGIN_ENV 键：activate/security_initial/…
  tier?: string;             // 显式 tier（优先于 mnsProfile.tier）
  includeB1?: boolean;       // 默认 false（冷链 x8=null）；webprofile 后 true
  includeTrace?: boolean;    // x-b3/x-xray（安全链多数不带）
  extraHeaders?: Record<string, string>;
  chain?: boolean;           // 冷启动安全链：限时，卡住的域本轮跳过
}

// 登录链签名请求（不抛错）：返回 {status, json, text}。
// 头集 = secHeaders(method) + x-s/x-t/x-s-common[/x-b3/x-xray] + cookie。
export async function loginSignedRequest(
  method: string,
  api: string,
  opts: LoginReqOpts = {},
): Promise<{ status: number; json: any; text: string; headers: Headers; hdrsSent?: any; urlSent?: string; bodySent?: string }> {
  const hostBase = apiBase(opts.host || EDITH);
  let apiLine = api;
  if (opts.query) {
    const qs: string[] = [];
    for (const [k, v] of Object.entries(opts.query)) {
      qs.push(`${encodeURIComponent(k)}=${encodeURIComponent(String(v))}`);
    }
    if (qs.length) apiLine += (api.includes("?") ? "&" : "?") + qs.join("&");
  }
  const url = hostBase + apiLine;
  const hdr = secHeaders(method);
  const seq = kvInc(K_SEQ);
  const signCount = kvInc(K_SIGN_COUNT);
  const le = opts.mnsProfile ? LOGIN_ENV[opts.mnsProfile] : undefined;
  const now = Date.now();
  const s = buildXs(apiLine, opts.data, currentA1(), currentLoadts(), seq, {
    tier: opts.tier || (le ? le.tier : undefined) ||
      (fingerprintReady() ? "0301" : "0101"),
    envConst: le ? le.envConst : undefined,
    envFpTail: le ? le.tail : undefined,
    deviceTag: deviceTag(),
    webSsk: getWebSsk(),
  });
  hdr["x-t"] = s.xT;
  if (opts.includeTrace) {
    const trace = buildTraceHeaders(seq);
    hdr["x-b3-traceid"] = trace["x-b3-traceid"];
    hdr["x-xray-traceid"] = trace["x-xray-traceid"];
  }
  hdr["x-s-common"] = buildXsCommon({
    a1: currentA1(),
    webBuild: currentWebBuild(),
    b1: opts.includeB1 ? loginB1Value() : null,
    signCount,
    dslPair: dslPairOf(now),
  });
  hdr["x-s"] = s.xS;
  if (opts.extraHeaders) {
    for (const [k, v] of Object.entries(opts.extraHeaders)) hdr[k] = v;
  }
  // 确保安全链/登录链请求也带 a1（host.importCookie 为 host-only，跨子域可能缺失）
  const jar = host.getCookieHeader(url);
  if (!jar.includes("a1=")) {
    const a1 = currentA1();
    hdr["Cookie"] = (jar ? jar + "; " : "") + `a1=${a1}; webId=${webIdOf(a1)}`;
  }
  const body = method.toUpperCase() === "GET" ? undefined
    : opts.data === undefined || opts.data === null ? undefined
    : JSON.stringify(opts.data);
  const res = await rawFetch(method, url, hdr, body, opts.chain);
  let json: any = null;
  try { json = res.text ? JSON.parse(res.text) : null; } catch { /* */ }
  return { status: res.status, json, text: res.text, headers: res.headers, hdrsSent: hdr, urlSent: url, bodySent: body };
}

// ---------- 会话引导（上游浏览器冷启动链完整移植） ----------

let bootPromise: Promise<void> | null = null;
let bootedAt = 0;
const DSL_TTL_MS = 5 * 60 * 1000;
const TIGA_TTL_MS = 5 * 60 * 1000;

// ensureSession：确保 _dsl/webSsk/gid 链路就绪；已登录（含导入 cookie）时
// 只做 _dsl/b1 刷新。bootstrap 结果缓存 15min，但如果会话被清空（logoutSession /
// 失败的 importCookie）则立即重跑引导链，避免空状态发 QR 请求被风控拒为「未验证」。
export async function ensureSession(): Promise<void> {
  if (
    bootedAt &&
    Date.now() - bootedAt < 15 * 60 * 1000 &&
    !!(kvGet(K_A1) || "").trim()
  ) {
    return;
  }
  if (bootPromise) return bootPromise;
  bootPromise = bootstrap().then(() => {
    bootedAt = Date.now();
    bootPromise = null;
  }).catch((e) => {
    bootPromise = null;
    throw e;
  });
  return bootPromise;
}

async function fetchDsl(force = false): Promise<void> {
  // 上游 dsl.py：as.xiaohongshu.com/api/sec/v1/ds?appId=…，getdss() 值即 _dsl，max-age=300
  const dslTs = kvGetNum(K_DSL_TS);
  if (!force && kvGet(K_DSL) && dslTs > 0 && Date.now() - dslTs < DSL_TTL_MS) return;
  try {
    const res = await rawFetch("GET",
      `${apiBase(AS)}/api/sec/v1/ds?appId=${APP_ID}`, {
        "User-Agent": UA,
        Referer: WWW + "/",
        Accept: "*/*",
      }, undefined, true);
    const m = /function\s+getdss\s*\(\s*\)\s*\{\s*return\s+'(\d+)'/.exec(res.text)
      || /(\d{13})/.exec(res.text);
    if (m && m[1]) {
      kvSet(K_DSL, m[1]);
      kvSet(K_DSL_TS, String(Date.now()));
    }
  } catch { /* dsl 缺失时 dslPairOf 有退化 */ }
}

async function refreshWebsectiga(): Promise<void> {
  const secRes = await loginSignedRequest("POST", "/api/sec/v1/scripting", {
    host: AS,
    data: { callFrom: "web", callback: "seccallback" },
    tier: "0101",
    mnsProfile: "security_callback",
    includeTrace: false,
    chain: true,
  }).catch(() => null);
  if (secRes && secRes.json && secRes.json.success && secRes.json.data) {
    const secPoisonId = String(secRes.json.data.secPoisonId || "");
    const program = String(secRes.json.data.data || "");
    if (program.length > 64) {
      try {
        const token = runScriptingProgram(program, {
          userAgent: UA,
          platform: "Win32",
          pageUrl: WWW + "/explore?channel_id=homefeed_recommend",
        });
        setCookieKV("websectiga", token, apiBase(EDITH));
        setCookieKV("websectiga", token, apiBase(WWW));
        setCookieKV("websectiga", token, apiBase(AS));
      } catch { /* JSVMP 失败则不发 websectiga */ }
      if (secPoisonId) {
        setCookieKV("sec_poison_id", secPoisonId, apiBase(EDITH));
        setCookieKV("sec_poison_id", secPoisonId, apiBase(WWW));
        setCookieKV("sec_poison_id", secPoisonId, apiBase(AS));
      }
      const tiga = Date.now();
      kvSet(K_TIGA_TS, String(tiga));
      kvSet(K_DSLLT, String(tiga));
    }
  }
}

// ensureQRSession：发起扫码登录前确保安全链时效（_dsl / websectiga 5 分钟刷新），
// 避免长期挂机后用过期的 websectiga/_dsl 创建二维码导致扫码确认时被风控拦截。
export async function ensureQRSession(): Promise<void> {
  await ensureSession();
  await fetchDsl();
  const tigaTs = kvGetNum(K_TIGA_TS);
  const hasTiga = !!cookieVal(apiBase(EDITH), "websectiga");
  if (!hasTiga || !tigaTs || Date.now() - tigaTs >= TIGA_TTL_MS) {
    await refreshWebsectiga().catch(() => { /* 尽力刷新，不阻塞扫码 */ });
  }
}

async function bootstrap(): Promise<void> {
  stalledHosts.clear();
  currentA1();
  currentLoadts();
  await fetchDsl();
  // 已就绪（导入 cookie / 上次激活）：只补 b1 与可选 webprofile
  if (fingerprintReady()) {
    businessB1();
    if (!gidReady() && kvGet(K_WEBPROFILE_OK) !== "1") {
      await postWebprofile().catch(() => { /* 可重试 */ });
    }
    return;
  }
  // 冷启动安全链：导航 → honeypot → redcaptcha → sem_sdk →
  // scripting(ds) → sbtsource → scripting(seccallback)+JSVMP → activate(+ssk)
  try {
    await securityChain();
  } catch {
    // 链失败不阻塞：0101/nop 档仍可尝试内容接口
  }
}

// 初始导航：抓 www 首页拿 abRequestId/acw_tc 等 Set-Cookie；
// 随后补齐浏览器 JS 写的客户端 cookie（webBuild/loadts/xsecappid/ets）。
async function navigationInit(): Promise<void> {
  const hdr: Record<string, string> = {
    "upgrade-insecure-requests": "1",
    "User-Agent": UA,
    "sec-ch-ua": UA_SEC_CH,
    "sec-ch-ua-mobile": "?0",
    "sec-ch-ua-platform": '"Windows"',
    Accept: "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,image/apng,*/*;q=0.8,application/signed-exchange;v=b3;q=0.7",
    "Accept-Language": ACCEPT_LANGUAGE_LOGIN,
    priority: "u=0, i",
    "sec-fetch-dest": "document",
    "sec-fetch-mode": "navigate",
    "sec-fetch-site": "none",
    "sec-fetch-user": "?1",
  };
  await rawFetch("GET", apiBase(WWW) + "/", hdr, undefined, true);
  const now = Date.now();
  const build = currentWebBuild();
  for (const target of [EDITH, SO, AS, WWW]) {
    const base = apiBase(target);
    setCookieKV("webBuild", build, base);
    setCookieKV("xsecappid", APP_ID, base);
    setCookieKV("loadts", String(currentLoadts()), base);
    setCookieKV("ets", String(now), base);
  }
}

async function securityChain(): Promise<void> {
  await navigationInit().catch(() => { /* abRequestId 可选 */ });

  // honeypot：POST /api/p/pj（未签名）
  await rawFetch("POST", apiBase(AS) + "/api/p/pj", {
    "sec-ch-ua-platform": '"Windows"',
    Referer: WWW + "/",
    "User-Agent": UA,
    Accept: "application/json, text/plain, */*",
    "sec-ch-ua": UA_SEC_CH,
    "Content-Type": "application/json;charset=UTF-8",
    "sec-ch-ua-mobile": "?0",
    "Accept-Language": ACCEPT_LANGUAGE_LOGIN,
    Origin: WWW,
    priority: "u=1, i",
    "sec-fetch-dest": "empty",
    "sec-fetch-mode": "cors",
    "sec-fetch-site": "same-site",
  }, '{"callFrom":"xhs-pc-web"}', true).catch(() => null);

  // redcaptcha（0201 security_initial + trace 头）
  await loginSignedRequest("POST", "/api/redcaptcha/v2/getconfig", {
    data: {},
    tier: "0201",
    mnsProfile: "security_initial",
    includeTrace: true,
    chain: true,
  }).catch(() => null);

  // sem_sdk（pages.xiaohongshu.com，GET，0201，无 trace）
  await loginSignedRequest("GET", "/data/sem_sdk", {
    host: PAGES,
    tier: "0201",
    mnsProfile: "security_initial",
    includeTrace: false,
    chain: true,
  }).catch(() => null);

  // scripting ds：拿 getdss()（=_dsl）——优先走服务端脚本
  const dsRes = await loginSignedRequest("POST", "/api/sec/v1/scripting", {
    host: AS,
    data: { callFrom: "web", callback: "getdss" },
    tier: "0201",
    mnsProfile: "security_initial",
    includeTrace: false,
    chain: true,
  }).catch(() => null);
  if (dsRes && dsRes.json && dsRes.json.success) {
    const txt = String((dsRes.json.data && dsRes.json.data.data) || "");
    const m = /function\s+getdss\s*\(\s*\)\s*\{\s*return\s+'(\d+)'/.exec(txt)
      || /(\d{13})/.exec(txt);
    if (m && m[1]) {
      kvSet(K_DSL, m[1]);
      kvSet(K_DSL_TS, String(Date.now()));
    }
  }

  // sbtsource（0201）
  await loginSignedRequest("POST", "/api/sec/v1/sbtsource", {
    host: AS,
    data: { callFrom: "web", appId: APP_ID },
    tier: "0201",
    mnsProfile: "security_initial",
    includeTrace: false,
    chain: true,
  }).catch(() => null);

  // seccallback（0101）：响应 data.data 为 JSVMP 程序，本地 eval 得 websectiga
  await refreshWebsectiga();

  // activate（0101 activate）：换 visitor web_session + ssk → fingerprint_ready
  await anonymousActivate();

  // webprofile（0301）：上报 profileData 换 gid（失败可重试，不阻塞）
  if (fingerprintReady() && !gidReady() && kvGet(K_WEBPROFILE_OK) !== "1") {
    await postWebprofile().catch(() => { /* */ });
  }
}

async function anonymousActivate(): Promise<void> {
  // client X25519 keypair → activate → ssk → shared → AES-256-GCM 解密
  const priv = randBytes(32);
  priv[0] &= 248;
  priv[31] = (priv[31] & 127) | 64;
  kvSet(K_PRIV, bytesToHex(priv));
  const pubB64 = b64Std(x25519PublicKey(priv));
  const res = await loginSignedRequest("POST", "/api/sns/web/v1/login/activate", {
    data: { client_public_key_base64: pubB64 },
    mnsProfile: "activate",
    chain: true,
  }).catch(() => null);
  if (!res || !res.json || !res.json.success) return;
  const data = res.json.data || {};
  setWebSession(String(data.session || ""));
  const enc = String(data.ssk || "");
  if (!enc) return;
  const blob = b64StdDecode(enc);
  if (blob.length < 12 + 16) return;
  const serverPubHex = "2abd22ca0b02bb78a760935708be24e09bb369843669f235c5bc1cec11fab26f";
  const serverPub: Bytes = [];
  for (let i = 0; i + 1 < serverPubHex.length; i += 2) {
    serverPub.push(parseInt(serverPubHex.slice(i, i + 2), 16) & 0xff);
  }
  const shared = x25519(priv, serverPub);
  const nonce = blob.slice(0, 12);
  const tag = blob.slice(blob.length - 16);
  const ct = blob.slice(12, blob.length - 16);
  const secret = aes256GcmDecrypt(shared, nonce, ct, tag);
  if (secret.length >= 32) {
    kvSet(K_WEBSSK, bytesToHex(secret));
    kvSet(K_FP_READY, "1"); // 上游 mark_fingerprint_ready(True)
  }
}

// webprofile：reference_profile.webProfile.fields（81 键模板）+ 动态 x44/x57/x83/x84
const WEB_PROFILE_FIELDS_JSON = "{\"x1\":\"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/155.0.0.0 Safari/537.36\",\"x2\":\"false\",\"x3\":\"zh-CN\",\"x4\":\"24\",\"x5\":\"32\",\"x6\":\"24\",\"x7\":\"Google Inc. (NVIDIA),ANGLE (NVIDIA, NVIDIA GeForce RTX 5060 Ti (0x00002D04) Direct3D11 vs_5_0 ps_5_0, D3D11)\",\"x8\":\"20\",\"x9\":\"2560;1440\",\"x10\":\"2560;1392\",\"x11\":\"-480\",\"x12\":\"Asia/Shanghai\",\"x13\":\"true\",\"x14\":\"true\",\"x15\":\"true\",\"x16\":\"false\",\"x17\":\"false\",\"x18\":\"un\",\"x19\":\"Win32\",\"x20\":\"un\",\"x21\":\"PDF Viewer,Chrome PDF Viewer,Chromium PDF Viewer,Microsoft Edge PDF Viewer,WebKit built-in PDF\",\"x22\":\"3c3e8ce593fc6dc512725073fcac1d26\",\"x23\":\"false\",\"x24\":\"false\",\"x25\":\"false\",\"x26\":\"false\",\"x27\":\"false\",\"x28\":\"10,false,false\",\"x29\":\"4,7,8\",\"x30\":\"swf object not loaded\",\"x31\":\"124.04347776696522\",\"x33\":\"0\",\"x34\":\"0\",\"x35\":\"0\",\"x36\":\"2\",\"x37\":\"0|0|0|0|0|0|0|0|0|1|0|0|0|0|0|0|0|0|1|0|0|0|0|0\",\"x38\":\"0|0|1|0|1|0|0|0|0|0|1|0|1|0|1|0|0|0|0|0|0|0|0|0|0|0|0|0|0|0|0|0|0|0|0|0|0|0|0\",\"x39\":\"4\",\"x40\":\"0\",\"x41\":\"0\",\"x42\":\"3.5.6\",\"x43\":\"Canvas not supported\",\"x44\":\"1792233156776\",\"x45\":\"__SEC_CAV__1-1-1-1-1|\",\"x46\":\"false\",\"x47\":\"1|0|0|0|0|0\",\"x48\":\"\",\"x49\":\"{list:[],type:}\",\"x50\":\"\",\"x51\":\"\",\"x52\":\"\",\"x54\":\"11311144241322244122\",\"x55\":\"260,280,240,280,260,260,260,240,240,240,240,240,240,360\",\"x56\":\"Google Inc. (NVIDIA)|ANGLE (NVIDIA, NVIDIA GeForce RTX 5060 Ti (0x00002D04) Direct3D11 vs_5_0 ps_5_0, D3D11)|0ebc53d03ea89d69525d81de558e2544|35\",\"x53\":\"993da9a681fd3994c9f53de11f2903b3\",\"x57\":\"abRequestId=c619573c-aae2-585d-9c54-2e52aeac8e5b; ets=1792231750645; webBuild=6.57.6; xsecappid=xhs-pc-web; a1=1a149563c3bkarx5s4qh1a1tf5714a90ogzxleel750000223438; webId=be5a99d21525fa0eab8fce47699aba66; gid=y0y4j2K4d4lKy0y4j2KqSkddqDT0FC2M4Axyu1W0y9i2WC28y40j81888JJq4qY8fWWd80fK; websectiga=2a3d3ea002e7d92b5c9743590ebd24010cf3710ff3af8029153751e41a6af4a3; sec_poison_id=78c66e8c-0f90-4d78-be0f-661006ef5f9f; loadts=1792233154833; unread={%22ub%22:%226aaf5e16000000000b00296b%22%2C%22ue%22:%226a933c46000000001f0011cc%22%2C%22uc%22:17}\",\"x58\":\"273\",\"x59\":\"49\",\"x60\":\"63\",\"x61\":\"1354\",\"x62\":\"2047\",\"x63\":\"0\",\"x64\":\"0\",\"x65\":\"0\",\"x66\":{\"referer\":\"\",\"location\":\"https://www.xiaohongshu.com/explore\",\"frame\":0},\"x67\":\"1|0\",\"x68\":\"0\",\"x69\":\"un\",\"x70\":[\"location\",\"getElementById\",\"getElementsByTagName\",\"querySelector\",\"querySelectorAll\",\"evaluate\"],\"x71\":\"true\",\"x72\":\"complete\",\"x73\":\"1390\",\"x74\":\"0|0|0\",\"x75\":\"Google Inc.\",\"x76\":\"true\",\"x77\":\"1|1|1|1|1|1|1|1|1|1\",\"x78\":{\"x\":0,\"y\":2777,\"left\":0,\"right\":290.828125,\"bottom\":2795,\"height\":18,\"top\":2777,\"width\":290.828125,\"font\":\"system-ui, \\\"Apple Color Emoji\\\", \\\"Segoe UI Emoji\\\", \\\"Segoe UI Symbol\\\", \\\"Noto Color Emoji\\\", -apple-system, \\\"Segoe UI\\\", Roboto, Ubuntu, Cantarell, \\\"Noto Sans\\\", sans-serif, BlinkMacSystemFont, \\\"Helvetica Neue\\\", Arial, \\\"PingFang SC\\\", \\\"PingFang TC\\\", \\\"PingFang HK\\\", \\\"Microsoft Yahei\\\", \\\"Microsoft JhengHei\\\"\"},\"x79\":\"14442|10737432682\",\"x80\":\"1|[object FileSystemDirectoryHandle]\",\"x82\":\"1|_BHjFmfUMEtxhI|_AUuXfEG27Xa3x|__XHS_AGENT_V2|__xhsPendingNotePoint25300ReportMap|__xhsReportedNotePoint25300RecordMap|anti_hp_sign_config|__rap_app_id__|__rap_report__|__rap_last_sign_cost__|__rap_last_transform_cost__|__rap_hijack_installed__|__ed1a7dddf7c818e4bd|__hp_xhs_search_input_state__|__h\",\"x83\":\"eyJkIjp7IjAiOjEzMiwiMSI6MTYyLCIyIjoxMDksIjMiOjExNiwiNCI6MTI5LCI1IjoxNjIsIjYiOjExNiwiNyI6MTExLCI4IjoyMDMsIjkiOjY2LCIxMCI6MTIyLCIxMSI6MjAsIjEyIjoxNTAsIjEzIjoxODYsIjE0IjoxMDIsIjE1IjoyMTEsIjE2Ijo1MSwiMTciOjE2MSwiMTgiOjEwOSwiMTkiOjEzMCwiMjAiOjE2MiwiMjEiOjEwOSwiMjIiOjEwOSwiMjMiOjIyMCwiMjQiOjAsIjI1IjozMSwiMjYiOjEzMSwiMjciOjE2MiwiMjgiOjExNiwiMjkiOjExNSwiMzAiOjIwNSwiMzEiOjIsIjMyIjoyMjAsIjMzIjoxNjEsIjM0IjoxMjAsIjM1IjoyMDUsIjM2IjoyLCIzNyI6MTU0LCIzOCI6MTYxLCIzOSI6MTIxLCI0MCI6MjA1LCI0MSI6MSwiNDIiOjIyOSwiNDMiOjEzMSwiNDQiOjE2MiwiNDUiOjExNiwiNDYiOjExNSwiNDciOjIwNSwiNDgiOjMsIjQ5IjoxMDAsIjUwIjoxNjEsIjUxIjoxMjAsIjUyIjoyMDUsIjUzIjoyLCI1NCI6MTI5LCI1NSI6MTYxLCI1NiI6MTIxLCI1NyI6MjA1LCI1OCI6MSwiNTkiOjI0OSwiNjAiOjEzMSwiNjEiOjE2MiwiNjIiOjExNiwiNjMiOjExNSwiNjQiOjIwNSwiNjUiOjQsIjY2Ijo2NiwiNjciOjE2MSwiNjgiOjEyMCwiNjkiOjIwNSwiNzAiOjIsIjcxIjoxMzcsIjcyIjoxNjEsIjczIjoxMjEsIjc0IjoyMDUsIjc1IjoyLCI3NiI6MTMzLCI3NyI6MTMxLCI3OCI6MTYyLCI3OSI6MTE2LCI4MCI6MTE1LCI4MSI6MjA1LCI4MiI6NCwiODMiOjEzOCwiODQiOjE2MSwiODUiOjEyMCwiODYiOjIwNSwiODciOjIsIjg4IjoxNDQsIjg5IjoxNjEsIjkwIjoxMjEsIjkxIjoyMDUsIjkyIjozLCI5MyI6MjQ0LCI5NCI6MTMxLCI5NSI6MTYyLCI5NiI6MTE2LCI5NyI6MTE1LCI5OCI6MjA1LCI5OSI6NCwiMTAwIjoyNDAsIjEwMSI6MTYxLCIxMDIiOjEyMCwiMTAzIjoyMDUsIjEwNCI6MiwiMTA1IjoxMjIsIjEwNiI6MTYxLCIxMDciOjEyMSwiMTA4IjoyMDUsIjEwOSI6NCwiMTEwIjoxMDIsIjExMSI6MTMxLCIxMTIiOjE2MiwiMTEzIjoxMTYsIjExNCI6MTE1LCIxMTUiOjIwNSwiMTE2Ijo1LCIxMTciOjQ0LCIxMTgiOjE2MSwiMTE5IjoxMjAsIjEyMCI6MjA1LCIxMjEiOjIsIjEyMiI6ODgsIjEyMyI6MTYxLCIxMjQiOjEyMSwiMTI1IjoyMDUsIjEyNiI6NCwiMTI3Ijo3NiwiMTI4IjoxMzEsIjEyOSI6MTYyLCIxMzAiOjExNiwiMTMxIjoxMTUsIjEzMiI6MjA1LCIxMzMiOjUsIjEzNCI6OTQsIjEzNSI6MTYxLCIxMzYiOjEyMCwiMTM3IjoyMDUsIjEzOCI6MiwiMTM5Ijo2NCwiMTQwIjoxNjEsIjE0MSI6MTIxLCIxNDIiOjIwNSwiMTQzIjo0LCIxNDQiOjQ0LCIxNDUiOjEzMSwiMTQ2IjoxNjIsIjE0NyI6MTE2LCIxNDgiOjExNSwiMTQ5IjoyMDUsIjE1MCI6NSwiMTUxIjoxOTMsIjE1MiI6MTYxLCIxNTMiOjEyMCwiMTU0IjoyMDUsIjE1NSI6MiwiMTU2Ijo1NiwiMTU3IjoxNjEsIjE1OCI6MTIxLCIxNTkiOjIwNSwiMTYwIjozLCIxNjEiOjE1MCwiMTYyIjoxMzEsIjE2MyI6MTYyLCIxNjQiOjExNiwiMTY1IjoxMTUsIjE2NiI6MjA1LCIxNjciOjUsIjE2OCI6MjQ0LCIxNjkiOjE2MSwiMTcwIjoxMjAsIjE3MSI6MjA1LCIxNzIiOjIsIjE3MyI6NDgsIjE3NCI6MTYxLCIxNzUiOjEyMSwiMTc2IjoyMDUsIjE3NyI6MywiMTc4Ijo0NiwiMTc5IjoxMzEsIjE4MCI6MTYyLCIxODEiOjExNiwiMTgyIjoxMTUsIjE4MyI6MjA1LCIxODQiOjYsIjE4NSI6MzgsIjE4NiI6MTYxLCIxODciOjEyMCwiMTg4IjoyMDUsIjE4OSI6MiwiMTkwIjo0NiwiMTkxIjoxNjEsIjE5MiI6MTIxLCIxOTMiOjIwNSwiMTk0IjoyLCIxOTUiOjE5MiwiMTk2IjoxMzEsIjE5NyI6MTYyLCIxOTgiOjExNiwiMTk5IjoxMTUsIjIwMCI6MjA1LCIyMDEiOjYsIjIwMiI6MTAwLCIyMDMiOjE2MSwiMjA0IjoxMjAsIjIwNSI6MjA1LCIyMDYiOjIsIjIwNyI6NDAsIjIwOCI6MTYxLCIyMDkiOjEyMSwiMjEwIjoyMDUsIjIxMSI6MiwiMjEyIjoxMjAsIjIxMyI6MTMxLCIyMTQiOjE2MiwiMjE1IjoxMTYsIjIxNiI6MTE1LCIyMTciOjIwNSwiMjE4Ijo2LCIyMTkiOjE1MSwiMjIwIjoxNjEsIjIyMSI6MTIwLCIyMjIiOjIwNSwiMjIzIjoyLCIyMjQiOjQyLCIyMjUiOjE2MSwiMjI2IjoxMjEsIjIyNyI6MjA1LCIyMjgiOjIsIjIyOSI6OTEsIjIzMCI6MTMxLCIyMzEiOjE2MiwiMjMyIjoxMTYsIjIzMyI6MTE1LCIyMzQiOjIwNSwiMjM1Ijo2LCIyMzYiOjIwMiwiMjM3IjoxNjEsIjIzOCI6MTIwLCIyMzkiOjIwNSwiMjQwIjoyLCIyNDEiOjUxLCIyNDIiOjE2MSwiMjQzIjoxMjEsIjI0NCI6MjA1LCIyNDUiOjIsIjI0NiI6NjAsIjI0NyI6MTMxLCIyNDgiOjE2MiwiMjQ5IjoxMTYsIjI1MCI6MTE1LCIyNTEiOjIwNSwiMjUyIjo2LCIyNTMiOjI1NSwiMjU0IjoxNjEsIjI1NSI6MTIwLCIyNTYiOjIwNSwiMjU3IjoyLCIyNTgiOjc0LCIyNTkiOjE2MSwiMjYwIjoxMjEsIjI2MSI6MjA1LCIyNjIiOjIsIjI2MyI6MjQsIjI2NCI6MTMxLCIyNjUiOjE2MiwiMjY2IjoxMTYsIjI2NyI6MTE1LCIyNjgiOjIwNSwiMjY5Ijo3LCIyNzAiOjQ5LCIyNzEiOjE2MSwiMjcyIjoxMjAsIjI3MyI6MjA1LCIyNzQiOjIsIjI3NSI6OTUsIjI3NiI6MTYxLCIyNzciOjEyMSwiMjc4IjoyMDUsIjI3OSI6MiwiMjgwIjo0LCIyODEiOjEzMSwiMjgyIjoxNjIsIjI4MyI6MTE2LCIyODQiOjExNSwiMjg1IjoyMDUsIjI4NiI6NywiMjg3Ijo5OSwiMjg4IjoxNjEsIjI4OSI6MTIwLCIyOTAiOjIwNSwiMjkxIjoyLCIyOTIiOjExMywiMjkzIjoxNjEsIjI5NCI6MTIxLCIyOTUiOjIwNSwiMjk2IjoyLCIyOTciOjUsIjI5OCI6MTMxLCIyOTkiOjE2MiwiMzAwIjoxMTYsIjMwMSI6MTE1LCIzMDIiOjIwNSwiMzAzIjo3LCIzMDQiOjE0OSwiMzA1IjoxNjEsIjMwNiI6MTIwLCIzMDciOjIwNSwiMzA4IjoyLCIzMDkiOjE3NywiMzEwIjoxNjEsIjMxMSI6MTIxLCIzMTIiOjIwNSwiMzEzIjoyLCIzMTQiOjQ0LCIzMTUiOjEzMSwiMzE2IjoxNjIsIjMxNyI6MTE2LCIzMTgiOjExNSwiMzE5IjoyMDUsIjMyMCI6NywiMzIxIjoxOTksIjMyMiI6MTYxLCIzMjMiOjEyMCwiMzI0IjoyMDUsIjMyNSI6MywiMzI2Ijo1OSwiMzI3IjoxNjEsIjMyOCI6MTIxLCIzMjkiOjIwNSwiMzMwIjoyLCIzMzEiOjE4NCwiMzMyIjoxMzEsIjMzMyI6MTYyLCIzMzQiOjExNiwiMzM1IjoxMTUsIjMzNiI6MjA1LCIzMzciOjcsIjMzOCI6MjQ5LCIzMzkiOjE2MSwiMzQwIjoxMjAsIjM0MSI6MjA1LCIzNDIiOjQsIjM0MyI6MywiMzQ0IjoxNjEsIjM0NSI6MTIxLCIzNDYiOjIwNSwiMzQ3IjozLCIzNDgiOjE4NiwiMzQ5IjoxMzEsIjM1MCI6MTYyLCIzNTEiOjExNiwiMzUyIjoxMTUsIjM1MyI6MjA1LCIzNTQiOjgsIjM1NSI6NDMsIjM1NiI6MTYxLCIzNTciOjEyMCwiMzU4IjoyMDUsIjM1OSI6NCwiMzYwIjoxMzEsIjM2MSI6MTYxLCIzNjIiOjEyMSwiMzYzIjoyMDUsIjM2NCI6NCwiMzY1IjowLCIzNjYiOjEzMSwiMzY3IjoxNjIsIjM2OCI6MTE2LCIzNjkiOjExNSwiMzcwIjoyMDUsIjM3MSI6OCwiMzcyIjoyMTQsIjM3MyI6MTYxLCIzNzQiOjEyMCwiMzc1IjoyMDUsIjM3NiI6NCwiMzc3IjoxMzQsIjM3OCI6MTYxLCIzNzkiOjEyMSwiMzgwIjoyMDUsIjM4MSI6MywiMzgyIjoyNDAsIjM4MyI6MTMxLCIzODQiOjE2MiwiMzg1IjoxMTYsIjM4NiI6MTE1LCIzODciOjIwNSwiMzg4Ijo5LCIzODkiOjI4LCIzOTAiOjE2MSwiMzkxIjoxMjAsIjM5MiI6MjA1LCIzOTMiOjQsIjM5NCI6MjM5LCIzOTUiOjE2MSwiMzk2IjoxMjEsIjM5NyI6MjA1LCIzOTgiOjMsIjM5OSI6MTkxLCI0MDAiOjEzMSwiNDAxIjoxNjIsIjQwMiI6MTE2LCI0MDMiOjExNSwiNDA0IjoyMDUsIjQwNSI6OSwiNDA2Ijo3OSwiNDA3IjoxNjEsIjQwOCI6MTIwLCI0MDkiOjIwNSwiNDEwIjo1LCI0MTEiOjgzLCI0MTIiOjE2MSwiNDEzIjoxMjEsIjQxNCI6MjA1LCI0MTUiOjMsIjQxNiI6MTg3LCI0MTciOjEzMSwiNDE4IjoxNjIsIjQxOSI6MTE2LCI0MjAiOjExNSwiNDIxIjoyMDUsIjQyMiI6OSwiNDIzIjoxMjksIjQyNCI6MTYxLCI0MjUiOjEyMCwiNDI2IjoyMDUsIjQyNyI6NSwiNDI4IjoxMzAsIjQyOSI6MTYxLCI0MzAiOjEyMSwiNDMxIjoyMDUsIjQzMiI6MywiNDMzIjoyMDEsIjQzNCI6MTMxLCI0MzUiOjE2MiwiNDM2IjoxMTYsIjQzNyI6MTE1LCI0MzgiOjIwNSwiNDM5Ijo5LCI0NDAiOjE3OSwiNDQxIjoxNjEsIjQ0MiI6MTIwLCI0NDMiOjIwNSwiNDQ0Ijo1LCI0NDUiOjE3MywiNDQ2IjoxNjEsIjQ0NyI6MTIxLCI0NDgiOjIwNSwiNDQ5IjozLCI0NTAiOjIyOCwiNDUxIjoxMzEsIjQ1MiI6MTYyLCI0NTMiOjExNiwiNDU0IjoxMTUsIjQ1NSI6MjA1LCI0NTYiOjksIjQ1NyI6MjM4LCI0NTgiOjE2MSwiNDU5IjoxMjAsIjQ2MCI6MjA1LCI0NjEiOjUsIjQ2MiI6MjEzLCI0NjMiOjE2MSwiNDY0IjoxMjEsIjQ2NSI6MjA1LCI0NjYiOjQsIjQ2NyI6MjgsIjQ2OCI6MTMxLCI0NjkiOjE2MiwiNDcwIjoxMTYsIjQ3MSI6MTE1LCI0NzIiOjIwNSwiNDczIjoxMCwiNDc0IjozNSwiNDc1IjoxNjEsIjQ3NiI6MTIwLCI0NzciOjIwNSwiNDc4Ijo1LCI0NzkiOjI0OCwiNDgwIjoxNjEsIjQ4MSI6MTIxLCI0ODIiOjIwNSwiNDgzIjo0LCI0ODQiOjEwNiwiNDg1IjoxMzEsIjQ4NiI6MTYyLCI0ODciOjExNiwiNDg4IjoxMTUsIjQ4OSI6MjA1LCI0OTAiOjEwLCI0OTEiOjg1LCI0OTIiOjE2MSwiNDkzIjoxMjAsIjQ5NCI6MjA1LCI0OTUiOjYsIjQ5NiI6OSwiNDk3IjoxNjEsIjQ5OCI6MTIxLCI0OTkiOjIwNSwiNTAwIjo0LCI1MDEiOjEyNCwiNTAyIjoxMzEsIjUwMyI6MTYyLCI1MDQiOjExNiwiNTA1IjoxMTUsIjUwNiI6MjA1LCI1MDciOjEwLCI1MDgiOjIyMywiNTA5IjoxNjEsIjUxMCI6MTIwLCI1MTEiOjIwNSwiNTEyIjo1LCI1MTMiOjI0OSwiNTE0IjoxNjEsIjUxNSI6MTIxLCI1MTYiOjIwNSwiNTE3Ijo0LCI1MTgiOjEwOCwiNTE5IjoxMzEsIjUyMCI6MTYyLCI1MjEiOjExNiwiNTIyIjoxMTUsIjUyMyI6MjA1LCI1MjQiOjExLCI1MjUiOjIwLCI1MjYiOjE2MSwiNTI3IjoxMjAsIjUyOCI6MjA1LCI1MjkiOjYsIjUzMCI6MSwiNTMxIjoxNjEsIjUzMiI6MTIxLCI1MzMiOjIwNSwiNTM0Ijo0LCI1MzUiOjEwMywiNTM2IjoxMzEsIjUzNyI6MTYyLCI1MzgiOjExNiwiNTM5IjoxMTUsIjU0MCI6MjA1LCI1NDEiOjExLCI1NDIiOjcxLCI1NDMiOjE2MSwiNTQ0IjoxMjAsIjU0NSI6MjA1LCI1NDYiOjYsIjU0NyI6MjUsIjU0OCI6MTYxLCI1NDkiOjEyMSwiNTUwIjoyMDUsIjU1MSI6NCwiNTUyIjoxNTAsIjU1MyI6MTYyLCI1NTQiOjEwOSwiNTU1IjoxMDEsIjU1NiI6MTQ4LCI1NTciOjEzMiwiNTU4IjoxNjIsIjU1OSI6MTE2LCI1NjAiOjExNSwiNTYxIjoyMDUsIjU2MiI6NCwiNTYzIjoyNDAsIjU2NCI6MTYxLCI1NjUiOjEyMCwiNTY2IjoyMDUsIjU2NyI6MiwiNTY4IjoxMjIsIjU2OSI6MTYxLCI1NzAiOjEyMSwiNTcxIjoyMDUsIjU3MiI6NCwiNTczIjoxMDIsIjU3NCI6MTYxLCI1NzUiOjExNiwiNTc2IjoyMTcsIjU3NyI6NDQsIjU3OCI6MTAwLCI1NzkiOjEwNSwiNTgwIjoxMTgsIjU4MSI6MzUsIjU4MiI6MTAxLCI1ODMiOjEyMCwiNTg0IjoxMTIsIjU4NSI6MTA4LCI1ODYiOjExMSwiNTg3IjoxMTQsIjU4OCI6MTAxLCI1ODkiOjQ1LCI1OTAiOjEwMywiNTkxIjoxMTcsIjU5MiI6MTA1LCI1OTMiOjEwMCwiNTk0IjoxMDEsIjU5NSI6NDUsIjU5NiI6MTA5LCI1OTciOjEwMSwiNTk4IjoxMTAsIjU5OSI6MTE3LCI2MDAiOjQ2LCI2MDEiOjEwNSwiNjAyIjoxMTAsIjYwMyI6MTAyLCI2MDQiOjExMSwiNjA1IjoxMTQsIjYwNiI6MTA5LCI2MDciOjk3LCI2MDgiOjExNiwiNjA5IjoxMDUsIjYxMCI6MTExLCI2MTEiOjExMCwiNjEyIjo0NSwiNjEzIjo5OSwiNjE0IjoxMTEsIjYxNSI6MTEwLCI2MTYiOjExNiwiNjE3Ijo5NywiNjE4IjoxMDUsIjYxOSI6MTEwLCI2MjAiOjEwMSwiNjIxIjoxMTQsIjYyMiI6MTMyLCI2MjMiOjE2MiwiNjI0IjoxMTYsIjYyNSI6MTE1LCI2MjYiOjIwNSwiNjI3Ijo1LCI2MjgiOjgzLCI2MjkiOjE2MSwiNjMwIjoxMjAsIjYzMSI6MjA1LCI2MzIiOjIsIjYzMyI6NjYsIjYzNCI6MTYxLCI2MzUiOjEyMSwiNjM2IjoyMDUsIjYzNyI6NCwiNjM4Ijo1MiwiNjM5IjoxNjEsIjY0MCI6MTE2LCI2NDEiOjE3NSwiNjQyIjoxMTcsIjY0MyI6MTA4LCI2NDQiOjQ2LCI2NDUiOjk5LCI2NDYiOjEwNCwiNjQ3Ijo5NywiNjQ4IjoxMTAsIjY0OSI6MTEwLCI2NTAiOjEwMSwiNjUxIjoxMDgsIjY1MiI6NDUsIjY1MyI6MTA4LCI2NTQiOjEwNSwiNjU1Ijo0NiwiNjU2IjoxMTYsIjY1NyI6MTMyLCI2NTgiOjE2MiwiNjU5IjoxMTYsIjY2MCI6MTE1LCI2NjEiOjIwNSwiNjYyIjo2LCI2NjMiOjExMCwiNjY0IjoxNjEsIjY2NSI6MTIwLCI2NjYiOjIwNSwiNjY3IjoyLCI2NjgiOjQwLCI2NjkiOjE2MSwiNjcwIjoxMjEsIjY3MSI6MjA1LCI2NzIiOjIsIjY3MyI6MTEzLCI2NzQiOjE2MSwiNjc1IjoxMTYsIjY3NiI6MTYzLCI2NzciOjEwMCwiNjc4IjoxMDUsIjY3OSI6MTE4LCI2ODAiOjEzMiwiNjgxIjoxNjIsIjY4MiI6MTE2LCI2ODMiOjExNSwiNjg0IjoyMDUsIjY4NSI6NywiNjg2IjoyMTIsIjY4NyI6MTYxLCI2ODgiOjEyMCwiNjg5IjoyMDUsIjY5MCI6MywiNjkxIjoxMTMsIjY5MiI6MTYxLCI2OTMiOjEyMSwiNjk0IjoyMDUsIjY5NSI6MiwiNjk2IjoyNTQsIjY5NyI6MTYxLCI2OTgiOjExNiwiNjk5IjoxNzksIjcwMCI6MTAwLCI3MDEiOjEwNSwiNzAyIjoxMTgsIjcwMyI6NDYsIjcwNCI6MTA4LCI3MDUiOjExMSwiNzA2IjoxMDMsIjcwNyI6MTA1LCI3MDgiOjExMCwiNzA5Ijo0NSwiNzEwIjo5OSwiNzExIjoxMTEsIjcxMiI6MTEwLCI3MTMiOjExNiwiNzE0Ijo5NywiNzE1IjoxMDUsIjcxNiI6MTEwLCI3MTciOjEwMSwiNzE4IjoxMTQsIjcxOSI6MTYxLCI3MjAiOjEwNywiNzIxIjoxMjgsIjcyMiI6MTYxLCI3MjMiOjExMiwiNzI0IjoxMzEsIjcyNSI6MTYzLCI3MjYiOjExNywiNzI3IjoxMDgsIjcyOCI6MTE0LCI3MjkiOjE0NiwiNzMwIjoxNDYsIjczMSI6MjAzLCI3MzIiOjY2LCI3MzMiOjEyMiwiNzM0IjoyMCwiNzM1IjoxNDksIjczNiI6OTksIjczNyI6MTU1LCI3MzgiOjY3LCI3MzkiOjUxLCI3NDAiOjIwNiwiNzQxIjowLCI3NDIiOjE1LCI3NDMiOjEzMywiNzQ0IjoxNTIsIjc0NSI6MTQ2LCI3NDYiOjIwMywiNzQ3Ijo2NiwiNzQ4IjoxMjIsIjc0OSI6MjAsIjc1MCI6MTUwLCI3NTEiOjkxLCI3NTIiOjI0NCwiNzUzIjoyMTIsIjc1NCI6MjA1LCI3NTUiOjIwNiwiNzU2IjowLCI3NTciOjUsIjc1OCI6MjMxLCI3NTkiOjMxLCI3NjAiOjE2MiwiNzYxIjoxMTIsIjc2MiI6MTE1LCI3NjMiOjE0NSwiNzY0IjoxMzEsIjc2NSI6MTYyLCI3NjYiOjExNiwiNzY3IjoxMTUsIjc2OCI6MjA1LCI3NjkiOjUsIjc3MCI6NTEsIjc3MSI6MTYxLCI3NzIiOjEwNCwiNzczIjoxOTQsIjc3NCI6MTYxLCI3NzUiOjEwMiwiNzc2IjoxOTUsIjc3NyI6MTYxLCI3NzgiOjEwMiwiNzc5IjoxNDUsIjc4MCI6MTMxLCI3ODEiOjE2MiwiNzgyIjoxMTYsIjc4MyI6MTE1LCI3ODQiOjIwNSwiNzg1Ijo3LCI3ODYiOjExNywiNzg3IjoxNjEsIjc4OCI6MTA0LCI3ODkiOjE5NCwiNzkwIjoxNjEsIjc5MSI6MTAyLCI3OTIiOjE5NX0sInYiOjEsImUiOiJtIn0=\"}";
const WEB_PROFILE_TELEMETRY_TPL = "{mt:{to:__TIME_ORIGIN__},m:{mm:31,me:4},k:{},p:{ulr:2,ps:1,f:1},st:{h:0,f:1,kr:0},ft:{ae:2.5540932739850417,ak:4.927237887556826,cdr:null,bf:{ar:1.463768115942029,fr:3.19351939237125},fi:732.2000000476837}}";
const WEB_PROFILE_I12_DYN = [18, 53, 69, 86, 103, 120];
const DES_KEY = utf8(DES_KEY_STR);

async function postWebprofile(): Promise<void> {
  const fields = safeJSON(WEB_PROFILE_FIELDS_JSON) || {};
  const now = Date.now();
  fields.x44 = String(now);
  // x57 = document.cookie 视图（藏 web_session/acw_tc 等）
  const docCookie = host.getCookieHeader(apiBase(EDITH)) || "";
  fields.x57 = docCookie;
  // x83：i12 数据（b64 JSON；动态索引写 seed=70）
  if (typeof fields.x83 === "string" && fields.x83) {
    try {
      const decoded = safeJSON(atobLatin1(fields.x83));
      if (decoded && decoded.d) {
        for (const idx of WEB_PROFILE_I12_DYN) decoded.d[String(idx)] = 70;
        fields.x83 = btoaLatin1(JSON.stringify(decoded));
      }
    } catch { /* 保留模板值 */ }
  }
  fields.x84 = WEB_PROFILE_TELEMETRY_TPL
    .split("__TIME_ORIGIN__").join(String(currentLoadts() + (-2618.8)));

  const serialized = JSON.stringify(fields);
  const b64 = btoaLatin1(serialized);
  const cipher = desEcbEncryptZeroPad(utf8Latin1(b64), DES_KEY);
  const profileData = bytesToHex(cipher);

  const res = await loginSignedRequest("POST", "/api/sec/v1/shield/webprofile", {
    host: AS,
    data: {
      platform: "Windows",
      sdkVersion: SIGN_VERSION,   // webProfileSdkVersion 与 signVersion 同
      svn: "2",
      profileData,
    },
    mnsProfile: "webprofile",
    includeB1: true,
    chain: true,
  });
  if (!res || !res.json || !res.json.success) {
    throw new Error(`webprofile rejected: status=${res && res.status} body=${(res && res.text || "").slice(0, 200)}`);
  }
  kvSet(K_WEBPROFILE_OK, "1");
}

function utf8Latin1(s: string): Bytes {
  const b: Bytes = [];
  for (let i = 0; i < s.length; i++) b.push(s.charCodeAt(i) & 0xff);
  return b;
}

// ---------- QR 登录链（上游 generate_qrcode/check_qrcode_status/status） ----------

// 诊断探针（调试专用 hook）：逐步跑引导链并返回各步状态。
// debugProbe — 全链健康诊断（非生产路径，仅 XHS_LIVE_TEST 探针用）：
// 逐步跑 navigation → dsl → honeypot → redcaptcha → scriptingDs → sbtsource →
// seccallback → websectiga JSVMP → activate → webprofile → userMe →
// feed → search/recommend → search/notes → qrCreate，回传每步 status/body。
export async function debugProbe(): Promise<any> {
  const out: any = { steps: {} as Record<string, unknown> };
  out.a1 = currentA1();
  out.loadts = currentLoadts();
  out.fpReady = fingerprintReady();
  try {
    const nav = await rawFetch("GET", apiBase(WWW) + "/", {
      "User-Agent": UA, Accept: "text/html,*/*;q=0.8",
    }).catch((e) => ({ status: -1, text: String(e) } as any));
    out.steps.navigation = { status: nav.status };
    const now = Date.now();
    const build = currentWebBuild();
    for (const target of [EDITH, SO, AS, WWW]) {
      const base = apiBase(target);
      setCookieKV("webBuild", build, base);
      setCookieKV("xsecappid", APP_ID, base);
      setCookieKV("loadts", String(currentLoadts()), base);
      setCookieKV("ets", String(now), base);
    }
  } catch (e) { out.steps.navigation = { err: String(e) }; }
  {
    const dres = await rawFetch("GET",
      `${apiBase(AS)}/api/sec/v1/ds?appId=${APP_ID}`, {
        "User-Agent": UA,
        Referer: WWW + "/",
        Accept: "*/*",
      }).catch((e) => ({ status: -1, text: String(e), headers: {} } as any));
    const m = /function\s+getdss\s*\(\s*\)\s*\{\s*return\s+'(\d+)'/.exec(dres.text || "")
      || /(\d{13})/.exec(dres.text || "");
    if (m && m[1]) kvSet(K_DSL, m[1]);
    out.steps.dsl = {
      status: dres.status,
      dsl: kvGet(K_DSL) || null,
      head: (dres.text || "").slice(0, 80),
    };
  }
  const hone = await rawFetch("POST", apiBase(AS) + "/api/p/pj", {
    Referer: WWW + "/", "User-Agent": UA,
    "Content-Type": "application/json;charset=UTF-8",
    Origin: WWW,
  }, '{"callFrom":"xhs-pc-web"}').catch((e) => ({ status: -1, text: String(e) } as any));
  out.steps.honeypot = { status: hone.status, body: (hone.text || "").slice(0, 200) };

  const rc = await loginSignedRequest("POST", "/api/redcaptcha/v2/getconfig", {
    data: {}, tier: "0201", mnsProfile: "security_initial", includeTrace: true,
  }).catch((e) => ({ status: -1, json: null, text: String(e) }));
  out.steps.redcaptcha = { status: rc.status, body: rc.text.slice(0, 200) };

  const ds = await loginSignedRequest("POST", "/api/sec/v1/scripting", {
    host: AS, data: { callFrom: "web", callback: "getdss" },
    tier: "0201", mnsProfile: "security_initial",
  }).catch((e) => ({ status: -1, json: null, text: String(e) }));
  out.steps.scriptingDs = { status: ds.status, body: ds.text.slice(0, 300) };

  const sbt = await loginSignedRequest("POST", "/api/sec/v1/sbtsource", {
    host: AS, data: { callFrom: "web", appId: APP_ID },
    tier: "0201", mnsProfile: "security_initial",
  }).catch((e) => ({ status: -1, json: null, text: String(e) }));
  out.steps.sbtsource = { status: sbt.status, body: sbt.text.slice(0, 200) };

  const sec = await loginSignedRequest("POST", "/api/sec/v1/scripting", {
    host: AS, data: { callFrom: "web", callback: "seccallback" },
    tier: "0101", mnsProfile: "security_callback",
  }).catch((e) => ({ status: -1, json: null, text: String(e) }));
  const prog = sec.json && sec.json.data ? String(sec.json.data.data || "") : "";
  out.steps.seccallback = {
    status: sec.status, success: !!(sec.json && sec.json.success),
    progLen: prog.length,
    secPoisonId: sec.json && sec.json.data ? sec.json.data.secPoisonId : null,
    bodyHead: sec.text.slice(0, 150),
    url: sec.urlSent, sentBody: sec.bodySent,
    hdrs: sec.hdrsSent || undefined,
  };
  if (prog.length > 64) {
    try {
      const token = runScriptingProgram(prog, { userAgent: UA, platform: "Win32" });
      out.steps.websectigaEval = { ok: true, token };
      setCookieKV("websectiga", token, apiBase(EDITH));
      setCookieKV("websectiga", token, apiBase(WWW));
      setCookieKV("websectiga", token, apiBase(AS));
      kvSet(K_TIGA_TS, String(Date.now()));
      kvSet(K_DSLLT, String(Date.now()));
      const spid = sec.json && sec.json.data ? String(sec.json.data.secPoisonId || "") : "";
      if (spid) {
        setCookieKV("sec_poison_id", spid, apiBase(EDITH));
        setCookieKV("sec_poison_id", spid, apiBase(WWW));
        setCookieKV("sec_poison_id", spid, apiBase(AS));
      }
    } catch (e) {
      out.steps.websectigaEval = { ok: false, err: String(e).slice(0, 500) };
    }
  }
  // activate
  const priv = randBytes(32);
  priv[0] &= 248; priv[31] = (priv[31] & 127) | 64;
  const pubB64 = b64Std(x25519PublicKey(priv));
  const act = await loginSignedRequest("POST", "/api/sns/web/v1/login/activate", {
    data: { client_public_key_base64: pubB64 },
    mnsProfile: "activate",
  }).catch((e) => ({ status: -1, json: null, text: String(e) }));
  out.steps.activate = { status: act.status, body: act.text.slice(0, 400) };
  if (act.json && act.json.success && act.json.data) {
    const d = act.json.data;
    out.steps.activate.session = !!d.session;
    out.steps.activate.sskLen = String(d.ssk || "").length;
    if (d.session) {
      setCookieKV("web_session", String(d.session), apiBase(EDITH));
      setCookieKV("web_session", String(d.session), apiBase(WWW));
    }
    if (d.ssk) {
      try {
        const blob = b64StdDecode(String(d.ssk));
        const serverPub: Bytes = [];
        const hex = "2abd22ca0b02bb78a760935708be24e09bb369843669f235c5bc1cec11fab26f";
        for (let i = 0; i + 1 < hex.length; i += 2) serverPub.push(parseInt(hex.slice(i, i + 2), 16) & 0xff);
        const secret = aes256GcmDecrypt(x25519(priv, serverPub), blob.slice(0, 12), blob.slice(12, blob.length - 16), blob.slice(-16));
        kvSet(K_WEBSSK, bytesToHex(secret));
        kvSet(K_FP_READY, "1");
        out.steps.activate.ssk = "ok";
      } catch (e) { out.steps.activate.ssk = String(e); }
    }
  }
  // 业务请求样例：homefeed（读签名头与响应摘要）
  try {
    const hdr = signHeaders("/api/sns/web/v1/homefeed", { probe: 1 }, apiBase(EDITH) + "/api/sns/web/v1/homefeed");
    out.steps.signSample = { xsLen: hdr["x-s"].length, xscLen: hdr["x-s-common"].length, rap: !!hdr["x-rap-param"], xy: hdr["xy-direction"] };
    const hf = await rawFetch("POST", apiBase(EDITH) + "/api/sns/web/v1/homefeed", {
      Referer: IMAGE_REFERER, "User-Agent": UA,
      Accept: "application/json, text/plain, */*",
      "Accept-Language": ACCEPT_LANGUAGE_BIZ,
      Origin: WWW, priority: "u=1, i",
      "sec-fetch-dest": "empty", "sec-fetch-mode": "cors", "sec-fetch-site": "same-site",
      "Content-Type": "application/json;charset=UTF-8",
      "x-s": hdr["x-s"], "x-t": hdr["x-t"], "x-s-common": hdr["x-s-common"],
      "x-b3-traceid": hdr["x-b3-traceid"], "x-xray-traceid": hdr["x-xray-traceid"],
      "x-rap-param": hdr["x-rap-param"] || "",
      "xy-direction": hdr["xy-direction"] || "",
    }, JSON.stringify(homefeedProbeBody())).catch((e) => ({ status: -1, text: String(e), headers: {} } as any));
    out.steps.homefeed = { status: hf.status, body: (hf.text || "").slice(0, 300) };
    try {
      const hb = JSON.parse(hf.text || "");
      const items = (hb && hb.data && hb.data.items) || [];
      const it = items[0];
      if (it) out.steps.homefeedNote = { id: String(it.id), xsec: String(it.xsec_token || "") };
      for (const i2 of items) {
        if (i2 && i2.note_card && i2.note_card.type === "video") {
          out.steps.homefeedVideo = { id: String(i2.id), xsec: String(i2.xsec_token || "") };
          break;
        }
      }
    } catch { /* */ }
  } catch (e) { out.steps.homefeed = { err: String(e) }; }
  // gid/webprofile 尝试（指纹就绪但未拿 gid 时）
  try {
    if (!gidReady() && kvGet(K_WEBSSK)) {
      try {
        await postWebprofile();
        out.steps.webprofile = { ok: true, gid: cookieVal(apiBase(EDITH), "gid") || null };
      } catch (e) { out.steps.webprofile = { err: String(e).slice(0, 400) }; }
    }
  } catch (e) { out.steps.webprofile = { err: String(e).slice(0, 300) }; }
  // user/me（EDITH，GET）
  try {
    const me = await loginSignedRequest("GET", "/api/sns/web/v2/user/me", {
      tier: "0301", mnsProfile: undefined, includeB1: true,
    });
    out.steps.userMe = { status: me.status, body: (me.text || "").slice(0, 200) };
  } catch (e) { out.steps.userMe = { err: String(e) }; }
  // search/recommend（EDITH，GET——上游 suggest 实抓端点）
  try {
    const hint = await loginSignedRequest("GET", "/api/sns/web/v1/search/recommend?keyword=xhs", {
      tier: "0301", includeB1: true,
    });
    out.steps.searchRecommend = { status: hint.status, body: (hint.text || "").slice(0, 200) };
  } catch (e) { out.steps.searchRecommend = { err: String(e) }; }
  // feed 详情（EDITH，POST）—— 用 homefeed 第一条 video 笔记（无则第一条）
  try {
    let hn = out.steps.homefeedVideo || out.steps.homefeedNote || {};
    const noteId = String(hn.id || "68faf038000000000702e9b2");
    const xsecToken = String(hn.xsec || "");
    const body = {
      source_note_id: noteId,
      image_formats: ["jpg", "webp", "avif"],
      extra: { need_body_topic: "1" },
      xsec_source: "pc_search",
      xsec_token: xsecToken,
    };
    const fr = await loginSignedRequest("POST", "/api/sns/web/v1/feed", {
      data: body, tier: "0301", includeB1: true,
    });
    out.steps.feed = { status: fr.status, body: (fr.text || "").slice(0, 200) };
    try {
      const fd = JSON.parse(fr.text || "");
      const nc = fd && fd.data && fd.data.items && fd.data.items[0] && fd.data.items[0].note_card;
      if (nc) out.steps.feedCard = {
        type: nc.type, keys: Object.keys(nc).slice(0, 30), imgN: (nc.image_list || []).length,
        videoKeys: nc.video ? Object.keys(nc.video) : null,
        mediaKeys: nc.video && nc.video.media ? Object.keys(nc.video.media) : null,
        streamKeys: nc.video && nc.video.media && nc.video.media.stream ? Object.keys(nc.video.media.stream) : null,
        h264Sample: nc.video && nc.video.media && nc.video.media.stream && nc.video.media.stream.h264 ? JSON.stringify(nc.video.media.stream.h264[0]).slice(0, 200) : null,
        ef4Sample: nc.video && nc.video.media && nc.video.media.stream && nc.video.media.stream.EF4 ? JSON.stringify(nc.video.media.stream.EF4[0]).slice(0, 300) : null,
        efKeys: nc.video && nc.video.media && nc.video.media.stream ? Object.keys(nc.video.media.stream) : null,
      };
    } catch { /* */ }
  } catch (e) { out.steps.feed = { err: String(e) }; }
  // so 域 search/notes（v2）
  try {
    const body = {
      keyword: "露营", page: 1, page_size: 20,
      search_id: "2" + Date.now().toString(36), sort: "general",
      note_type: 0, ext_flags: [], geo: "",
      image_formats: ["jpg", "webp", "avif"],
      session_id: "3f6e15a2-1b3c-4d5e-9f7a-0b1c2d3e4f56",
    };
    const bodyStr = JSON.stringify(body);
    const hdr = signHeaders("/api/sns/web/v2/search/notes", body, apiBase(SO) + "/api/sns/web/v2/search/notes");
    out.steps.searchSign = { xsLen: hdr["x-s"].length, xsc: hdr["x-s-common"], rap: !!hdr["x-rap-param"] };
    const h2: Record<string, string> = {
      Referer: IMAGE_REFERER, "User-Agent": UA,
      Accept: "application/json, text/plain, */*",
      "Accept-Language": ACCEPT_LANGUAGE_BIZ,
      Origin: WWW, priority: "u=1, i",
      "sec-fetch-dest": "empty", "sec-fetch-mode": "cors", "sec-fetch-site": "same-site",
      "Content-Type": "application/json;charset=UTF-8",
      "x-s": hdr["x-s"], "x-t": hdr["x-t"], "x-s-common": hdr["x-s-common"],
      "x-b3-traceid": hdr["x-b3-traceid"], "x-xray-traceid": hdr["x-xray-traceid"],
      "x-rap-param": hdr["x-rap-param"] || "",
    };
    const sres = await rawFetch("POST", apiBase(SO) + "/api/sns/web/v2/search/notes", h2, bodyStr)
      .catch((e) => ({ status: -1, text: String(e), headers: {} } as any));
    out.steps.search = { status: sres.status, body: (sres.text || "").slice(0, 300) };
  } catch (e) { out.steps.search = { err: String(e) }; }
  // QR 创建（登录入口，EDITH GET）—— 只测 create，不轮询
  try {
    const qr = await qrCreate();
    out.steps.qrCreate = { ok: !!qr.qrId, qrId: qr.qrId.slice(0, 16) + "…", url: qr.url.slice(0, 80) };
  } catch (e) { out.steps.qrCreate = { err: String(e).slice(0, 300) }; }
  out.cookies = (host.getCookieHeader(apiBase(EDITH)) || "").split(";").map((s) => s.split("=")[0].trim()).filter(Boolean);
  return out;
}

function homefeedProbeBody(): Record<string, unknown> {
  return {
    category: "homefeed_recommend", cursor_score: "", num: 20,
    refresh_type: 1, note_index: 0,
    unread_begin_note_id: "", unread_end_note_id: "", unread_note_count: 0,
    image_formats: ["jpg", "webp", "avif"],
    search_key: "", need_num: 18, need_filter_image: false,
  };
}


// 网页版登录框（2026-12-20 Login.8c6f5b1e.js）：create 传 qrType 1，回的 url 是
// www.xiaohongshu.com/mobile/login?qrId=… 普通网页链接——小红书 App 认得它，微信扫到就打开
// 这页走授权，所以同一张码两边都能扫（网页写「可用 小红书 或 微信 扫码」）。
// sessionExpiredReason=1 是上次的登录因「电脑设备登录超限」被挤掉了。
export async function qrCreate(): Promise<{ qrId: string; code: string; url: string; deviceLimit: boolean }> {
  const res = await loginSignedRequest("POST", "/api/sns/web/v1/login/qrcode/create", {
    data: { qr_type: 1 },
    tier: "0301",
    mnsProfile: "qrcode_create",
    includeB1: false,   // create 在 b1 采集完成前发出（x8=null）
  });
  if (res.status === 461 || res.status === 471 || res.headers.get("verifytype")) {
    throw new Error("小红书要求先完成安全验证，暂时不能在这里扫码登录");
  }
  const d = (res && res.json && res.json.data) || {};
  if (!res.json || !res.json.success || !d.qr_id || !d.code) {
    throw new Error((res.json && res.json.msg) || "qrcode/create failed");
  }
  return {
    qrId: String(d.qr_id), code: String(d.code), url: String(d.url || d.code),
    deviceLimit: Number(d.session_expired_reason ?? d.sessionExpiredReason) === 1,
  };
}

// 轮询 /api/qrcode/userinfo：codeStatus 0 待扫/1 已扫/2 已确认/3 过期，拿不到是 -1。
// 已确认的那次回复可能用 Set-Cookie 带上账号的 web_session，一并交给 qrFinalize。
export async function qrUserinfo(qrId: string, code: string): Promise<{ status: number; session: string; verify?: boolean }> {
  const res = await loginSignedRequest("POST", "/api/qrcode/userinfo", {
    data: { qrId, code },
    tier: "0301",
    mnsProfile: "qrcode_poll",
    includeB1: true,    // 首个 userinfo 轮询携带 b1
  });
  if (res.status === 461 || res.status === 471 || res.headers.get("verifytype")) {
    return { status: -1, session: "", verify: true };
  }
  const st = res && res.json && res.json.data ? res.json.data.codeStatus : undefined;
  if (st === undefined || st === null) return { status: -1, session: "" };
  return { status: Number(st), session: setCookieValue(res.headers, "web_session") };
}

// 手机上确认（userinfo 报 2）之后的收尾。网页版这时调一次 GET qrcode/status，却不看
// 它的响应体：除了风控，成败都直接当登录完成（Login.8c6f5b1e.js callQrcodeStatusApi）。
// 正式 web_session 由 Set-Cookie 下发，有时也在 login_info.session。#1153 的
// 「code_status=undefined」就是把响应体当成了闸门：服务端回 success，data 里却没有
// code_status，已经成功的登录被判成失败。
// 是否登上以 user/me 为准：不是访客就成；还是访客说明会话没到，返回 false 让下一轮再来。
// status 还报 0/1 也是 false（userinfo 先到 2，2026-12-19 MSI 实测）。风控抛出中文原因。
export async function qrFinalize(qrId: string, code: string, userinfoSession: string): Promise<boolean> {
  const priv = randBytes(32);
  priv[0] &= 248;
  priv[31] = (priv[31] & 127) | 64;
  const pubB64 = b64Std(x25519PublicKey(priv));
  const res = await loginSignedRequest("GET", "/api/sns/web/v1/login/qrcode/status", {
    query: { qr_id: qrId, code, client_public_key_base64: pubB64 },
    tier: "0301",
    mnsProfile: "qrcode_poll",
    includeB1: true,
    // 网页版的 loginParamsInterceptor 给 status 加这个头；值按 UA（Windows Chrome）算。
    extraHeaders: { "x-login-mode": "", "x-pc-login-params": "platform=Windows&browser=Chrome&type=0" },
  });
  if (res.status === 461 || res.status === 471 || res.headers.get("verifytype")) {
    throw new Error("小红书要求先完成安全验证，暂时不能在这里扫码登录");
  }
  const d = (res.json && res.json.data) || {};
  if (d.code_status === 0 || d.code_status === 1) return false;
  const info = d.login_info || {};
  const session = String(info.session || "") || setCookieValue(res.headers, "web_session") || userinfoSession;
  setWebSession(session);
  const secure = String(info.secure_session || "");
  if (secure && !setCookieValue(res.headers, "web_session_sec")) {
    for (const target of [EDITH, SO, WWW, AS]) setCookieKV("web_session_sec", secure, apiBase(target));
  }
  const idToken = String(info.id_token || "");
  if (idToken && !setCookieValue(res.headers, "id_token")) {
    for (const target of [EDITH, SO, WWW, AS]) setCookieKV("id_token", idToken, apiBase(target));
  }
  const enc = String(info.ssk || "");
  if (enc) {
    try {
      const blob = b64StdDecode(enc);
      if (blob.length >= 60) {
        const serverPubHex = "2abd22ca0b02bb78a760935708be24e09bb369843669f235c5bc1cec11fab26f";
        const serverPub: Bytes = [];
        for (let i = 0; i + 1 < serverPubHex.length; i += 2) {
          serverPub.push(parseInt(serverPubHex.slice(i, i + 2), 16) & 0xff);
        }
        const shared = x25519(priv, serverPub);
        const secret = aes256GcmDecrypt(
          shared, blob.slice(0, 12), blob.slice(12, blob.length - 16), blob.slice(-16));
        if (secret.length >= 32) {
          kvSet(K_WEBSSK, bytesToHex(secret));
          kvSet(K_FP_READY, "1");
        }
      }
    } catch { /* ssk 解密失败不阻断登录 */ }
  }
  let me: any = null;
  try {
    me = await fetchUserMeWithFallback();
  } catch (e) {
    if (e instanceof ApiError && e.verify) {
      // 已明确拿到新登录态与 user_id 时不因 user/me 风控阻断；否则报安全验证以便切换网页扫码
      const infoUid = String(info.user_id || "").trim();
      if (session && infoUid) {
        kvSet(K_USER_ID, infoUid);
        kvSet(K_NICKNAME, String(info.nickname || ""));
        kvSet("__session_authenticated", "true");
        return true;
      }
      throw new Error("小红书要求先完成安全验证，暂时不能在这里扫码登录");
    }
    return false;
  }
  if (!me || me.guest || !me.user_id) return false;
  kvSet(K_USER_ID, String(me.user_id));
  kvSet(K_NICKNAME, String(me.nickname || ""));
  kvSet("__session_authenticated", "true");
  return true;
}

async function fetchUserMeWithFallback(): Promise<any> {
  try {
    return await signedRequest("GET", "/api/sns/web/v2/user/me");
  } catch (e) {
    if (e instanceof ApiError && e.status === 406) {
      return await signedRequest("GET", "/api/sns/web/v2/user/me", { useXyw: true });
    }
    throw e;
  }
}

// ---------- 登录态 ----------

export interface AuthSnapshot {
  authenticated: boolean;
  guest?: boolean;
  userId?: string;
  nickname?: string;
  avatar?: string;
}

export async function authStatus(): Promise<AuthSnapshot> {
  const webSession = cookieVal(apiBase(EDITH), "web_session") || "";
  if (!webSession) {
    return { authenticated: false };
  }
  try {
    const data = await signedRequest("GET", "/api/sns/web/v2/user/me");
    // 访客激活（activate）也发 web_session，user/me 对访客回 {guest:true, user_id}（2026-12-17 线上实测），不算登录。
    if (data?.guest) {
      kvSet(K_USER_ID, "");
      kvSet(K_NICKNAME, "");
      return { authenticated: false, guest: true };
    }
    const uid = String(data?.user_id || data?.id || "").trim();
    const nick = String(data?.nickname || "").trim();
    if (uid) kvSet(K_USER_ID, uid);
    if (nick) kvSet(K_NICKNAME, nick);
    return {
      authenticated: true,
      userId: uid || undefined,
      nickname: nick || undefined,
      avatar: data?.avatar || data?.images || undefined,
    };
  } catch (e) {
    if (e instanceof ApiError && e.verify && kvGet(K_USER_ID)) {
      // 风控挡了 user/me，但此前登录过的账号还在：仍按已登录算
      return { authenticated: true, userId: kvGet(K_USER_ID), nickname: kvGet(K_NICKNAME) || undefined };
    }
    return { authenticated: false };
  }
}

// 读取 cURL 命令中的参数值：支持 '...'、$'...'、"..."（含 \" 转义）、'\'' 拼接及未加引号值。
function readCurlArg(s: string, start: number): { value: string; next: number } {
  let i = start;
  while (i < s.length && (s[i] === " " || s[i] === "\t")) i++;
  if (i >= s.length) return { value: "", next: i };
  let out = "";
  let matched = false;
  while (i < s.length && s[i] !== " " && s[i] !== "\t" && s[i] !== "\r" && s[i] !== "\n") {
    if (s[i] === "$" && s[i + 1] === "'") {
      matched = true;
      i += 2;
      while (i < s.length) {
        const ch = s[i++];
        if (ch === "\\") {
          if (i >= s.length) break;
          const esc = s[i++];
          if (esc === "n") out += "\n";
          else if (esc === "r") out += "\r";
          else if (esc === "t") out += "\t";
          else out += esc;
          continue;
        }
        if (ch === "'") break;
        out += ch;
      }
      continue;
    }
    if (s[i] === "'") {
      matched = true;
      i++;
      while (i < s.length && s[i] !== "'") out += s[i++];
      if (i < s.length && s[i] === "'") i++;
      continue;
    }
    if (s[i] === '"') {
      matched = true;
      i++;
      while (i < s.length) {
        const ch = s[i++];
        if (ch === "\\") {
          if (i >= s.length) break;
          const next = s[i++];
          if (next === '"' || next === "\\" || next === "$" || next === "`") out += next;
          else out += "\\" + next;
          continue;
        }
        if (ch === '"') break;
        out += ch;
      }
      continue;
    }
    if (s[i] === "\\" && i + 1 < s.length) {
      matched = true;
      out += s[i + 1];
      i += 2;
      continue;
    }
    if (matched) break;
    while (i < s.length && s[i] !== " " && s[i] !== "\t" && s[i] !== "\r" && s[i] !== "\n" && s[i] !== "'" && s[i] !== '"' && s[i] !== "\\") {
      out += s[i++];
    }
    matched = true;
  }
  return { value: out, next: i };
}

function unescapeCmdCurl(raw: string): string {
  // 先展开 ^ 续行，再单遍还原 cmd 转义（保留 ^\^" / \^" 中的 \" 供引号扫描器识别）。
  const flat = raw.replace(/\^[ \t]*\r?\n/g, " ");
  let out = "";
  for (let i = 0; i < flat.length; i++) {
    if (flat[i] === "^" && i + 1 < flat.length) {
      const next = flat[i + 1];
      if (next === "\\" && flat[i + 2] === "^" && flat[i + 3] === '"') {
        out += '\\"';
        i += 3;
        continue;
      }
      if ("\"%!&;=|<>()^".includes(next)) {
        out += next;
        i++;
        continue;
      }
    }
    out += flat[i];
  }
  return out;
}

function cookieFromCurl(s: string): string {
  const isCmd = /\^[ \t]*\r?\n/.test(s) || /\^"/.test(s) || /^curl\.exe\s/i.test(s);
  const flat = (isCmd ? unescapeCmdCurl(s) : s).replace(/\\\r?\n/g, " ");
  const found: string[] = [];
  const flagRe = /(?:^|[\s])(-b|--cookie|-H|--header)(?:=|\s+)/gi;
  let m: RegExpExecArray | null;
  while ((m = flagRe.exec(flat)) !== null) {
    const flag = m[1].toLowerCase();
    const { value, next } = readCurlArg(flat, m.index + m[0].length);
    flagRe.lastIndex = Math.max(next, m.index + m[0].length);
    const v = value.trim();
    if (!v) continue;
    if (flag === "-b" || flag === "--cookie") {
      found.push(v);
    } else if (/^cookie\s*:/i.test(v)) {
      const cv = v.replace(/^cookie\s*:/i, "").trim();
      if (cv) found.push(cv);
    }
  }
  if (found.length) return found.join("; ");
  for (const line of flat.split(/\r?\n/)) {
    const idx = line.toLowerCase().indexOf("cookie:");
    if (idx >= 0) {
      const val = line.slice(idx + 7).trim().replace(/^["'\s]+|["'^\\\s]+$/g, "");
      if (val) return val;
    }
  }
  return "";
}

function cookieFromPowerShell(s: string): string {
  const pairs: string[] = [];
  const seen = new Set<string>();
  const cookieCallRe = /New-Object\s+System\.Net\.Cookie\s*\(\s*(['"])([^'"]+)\1\s*,\s*(['"])((?:`[\s\S]|''|[^'"])*)\3/gi;
  let m: RegExpExecArray | null;
  while ((m = cookieCallRe.exec(s)) !== null) {
    const name = m[2].trim();
    let val = m[4];
    if (m[3] === '"') val = val.replace(/`([`"\\$])/g, "$1");
    else val = val.replace(/''/g, "'");
    val = val.trim();
    if (name && val && !seen.has(name)) {
      seen.add(name);
      pairs.push(`${name}=${val}`);
    }
  }
  if (pairs.length) return pairs.join("; ");
  const hdrRe = /(?:["']cookie["']|\bcookie)\s*=\s*(['"])((?:`[\s\S]|''|[^'"])*)\1/i;
  const hm = hdrRe.exec(s);
  if (hm) {
    let val = hm[2];
    if (hm[1] === '"') val = val.replace(/`([`"\\$])/g, "$1");
    else val = val.replace(/''/g, "'");
    return val.trim();
  }
  return "";
}

function cookieFromTSV(s: string): string {
  const pairs: string[] = [];
  const seen = new Set<string>();
  for (const rawLine of s.split(/\r?\n/)) {
    let line = rawLine.trim();
    if (!line) continue;
    let isHttpOnlyNetscape = false;
    if (/^#httponly_/i.test(line)) {
      line = line.slice("#httponly_".length);
      isHttpOnlyNetscape = true;
    } else if (line.startsWith("#")) {
      continue;
    }
    const fields = line.split("\t");
    if (fields.length < 2) continue;
    const isNetscape =
      isHttpOnlyNetscape ||
      (fields.length >= 7 &&
        /^(?:TRUE|FALSE)$/i.test(fields[1].trim()) &&
        /^(?:TRUE|FALSE)$/i.test(fields[3].trim()) &&
        fields[2].trim().startsWith("/"));
    let name = "";
    let val = "";
    if (isNetscape && fields.length >= 7) {
      name = fields[5].trim();
      val = fields.slice(6).join("\t").trim();
    } else if (
      fields.length >= 4 &&
      fields[3].trim().startsWith("/") &&
      (fields[2].includes(".") || fields[2].trim().toLowerCase() === "localhost")
    ) {
      name = fields[0].trim();
      val = fields[1].trim();
    } else if (fields.length === 2 && /^[!#$%&'*+\-.^_`|~0-9A-Za-z]+$/.test(fields[0].trim()) && !/^https?:\/\//i.test(fields[1].trim())) {
      name = fields[0].trim();
      val = fields[1].trim();
    }
    if (!name || !val || (name.toLowerCase() === "name" && val.toLowerCase() === "value")) continue;
    if (!seen.has(name)) {
      seen.add(name);
      pairs.push(`${name}=${val}`);
    }
  }
  return pairs.join("; ");
}

// cookieFromPaste 是用户从浏览器复制来的登录态里的 Cookie 串：整段「Cookie: …」请求头、
// 多行 Request Headers、k=v; k2=v2、开发者工具「复制为 cURL」（bash / Windows cmd）、
// 「复制为 PowerShell」、「复制为 fetch」、Application→Cookies 表格 / Netscape cookies.txt、
// 或 {cookie} / {cookies:[{name,value}]} / [{name,value}] / {k:v} JSON。
export function cookieFromPaste(raw: string): string {
  let s = (raw || "").trim();
  if (!s) return "";
  if (/^curl(\.exe)?\s/i.test(s)) {
    return cookieFromCurl(s);
  }
  if (/(?:Invoke-WebRequest|Invoke-RestMethod|System\.Net\.Cookie|WebRequestSession)/i.test(s)) {
    const ps = cookieFromPowerShell(s);
    if (ps) return ps;
  }
  if (/^(?:await\s+)?fetch\s*\(/i.test(s)) {
    const fm = s.match(/(?:["']cookie["']|\bcookie)\s*:\s*(['"])((?:\\.|[^\\])*?)\1/i);
    if (fm) return fm[2].replace(/\\(["'\\])/g, "$1").trim();
    return "";
  }
  if (s.startsWith("{") || s.startsWith("[")) {
    const j = safeJSON(s);
    const list = Array.isArray(j) ? j : Array.isArray(j?.cookies) ? j.cookies : null;
    if (list) return list.filter((c: any) => c?.name && c?.value).map((c: any) => `${c.name}=${c.value}`).join("; ");
    if (typeof j?.cookie === "string") s = j.cookie.trim();
    else if (j && typeof j === "object" && !Array.isArray(j) && typeof j.web_session === "string") {
      return Object.entries(j)
        .filter(([, v]) => typeof v === "string" || typeof v === "number")
        .map(([k, v]) => `${k}=${String(v)}`)
        .join("; ");
    }
  }
  if (s.includes("\t")) {
    const tsv = cookieFromTSV(s);
    if (tsv) return tsv;
  }
  if (/\r?\n/.test(s)) {
    const lines = s.split(/\r?\n/).map((l) => l.trim());
    for (let i = 0; i < lines.length; i++) {
      const line = lines[i];
      if (/^cookie\s*:/i.test(line)) {
        const rest = line.replace(/^cookie\s*:/i, "").trim();
        if (rest) return rest;
        if (i + 1 < lines.length && lines[i + 1].includes("=")) return lines[i + 1];
      }
      if (/^cookie$/i.test(line) && i + 1 < lines.length && lines[i + 1].includes("=")) {
        return lines[i + 1];
      }
    }
  }
  s = s.replace(/^cookie\s*:\s*/i, "").trim();
  if ((s.startsWith('"') && s.endsWith('"')) || (s.startsWith("'") && s.endsWith("'"))) {
    s = s.slice(1, -1).trim();
  }
  return s.replace(/[\r\n]+/g, " ");
}

// importCookie 把浏览器里已登录的 Cookie 写进各业务域，盖掉访客的同名 cookie（含
// .xiaohongshu.com 上的），再用 user/me 核对：没有 web_session、是访客、已失效都报中文原因，
// 并退回未登录（清掉刚写的）；风控挡住无法核对时保留 Cookie，让用户稍后刷新。
export async function importCookie(raw: string): Promise<void> {
  const pairs: [string, string][] = [];
  for (const seg of cookieFromPaste(raw).split(";")) {
    const i = seg.indexOf("=");
    const name = i > 0 ? seg.slice(0, i).trim() : "";
    const value = i > 0 ? seg.slice(i + 1).replace(/[\r\n]+/g, "").trim() : "";
    if (name && value && /^[!#$%&'*+\-.^_`|~0-9A-Za-z]+$/.test(name)) {
      pairs.push([name, value]);
    }
  }
  if (!pairs.some(([name, value]) => name === "web_session" && value)) {
    throw new Error("这段内容里没有 web_session，请在已登录的小红书网页上复制 Cookie 或 cURL");
  }
  // 清掉旧访客会话遗留的 webSsk/b1 等签名态，避免用访客 webSsk 给导入的正式 Cookie 签名触发风控。
  for (const k of [K_WEBSSK, K_PRIV, K_B1, K_LOGIN_B1, K_WEBPROFILE_OK]) {
    kvSet(k, null);
  }
  bootedAt = 0;
  let hasA1 = false;
  let hasWebId = false;
  let importedA1 = "";
  let hasTiga = false;
  for (const [name, value] of pairs) {
    for (const target of [EDITH, SO, WWW, AS]) setCookieKV(name, value, apiBase(target));
    if (name === "a1") {
      kvSet(K_A1, value);
      hasA1 = true;
      importedA1 = value;
    }
    if (name === "webId") hasWebId = true;
    if (name === "gid") kvSet(K_GID, value);
    if (name === "webBuild") kvSet(K_WEB_BUILD, value);
    if (name === "loadts") kvSet(K_LOADTS, value);
    if (name === "abRequestId") kvSet(K_ABID, value);
    if (name === "websectiga") hasTiga = true;
  }
  if (hasA1 && !hasWebId && importedA1) {
    const wid = webIdOf(importedA1);
    for (const target of [EDITH, SO, WWW, AS]) setCookieKV("webId", wid, apiBase(target));
  }
  if (!hasA1) currentA1();
  if (hasTiga) {
    const now = String(Date.now());
    kvSet(K_TIGA_TS, now);
    kvSet(K_DSLLT, now);
  }
  kvSet(K_FP_READY, "1");
  await fetchDsl();
  let me: any;
  try {
    me = await fetchUserMeWithFallback();
  } catch (e) {
    if (e instanceof ApiError && e.verify) {
      throw new Error("Cookie 已保存，但小红书要求安全验证，暂时核对不了登录状态，请稍后刷新");
    }
    logoutSession();
    throw new Error(`这段 Cookie 无效或已过期（${String((e as any)?.message || e).replace(/^xhs: /, "").slice(0, 80)}），请重新复制`);
  }
  if (!me || me.guest || !me.user_id) {
    logoutSession();
    throw new Error("这段 Cookie 是未登录（访客）状态，请先在小红书网页上登录，再复制");
  }
  kvSet(K_USER_ID, String(me.user_id));
  kvSet(K_NICKNAME, String(me.nickname || ""));
  kvSet("__session_authenticated", "true");
}

function safeJSON(s: string): any {
  try { return JSON.parse(s); } catch { return null; }
}

// notePageCard 读笔记网页的服务端渲染（window.__INITIAL_STATE__），键名转成 /feed 的
// 下划线写法。/feed 被风控拦（verifytype=301）时网页照样给全文和图片（2026-12-18 实测）。
// 笔记已删或不可见时网页跳 /404（error_code=300031），抛 -510；拿不到页面状态时返回 null。
export async function notePageCard(noteID: string, xsecToken?: string): Promise<any> {
  const url = `${apiBase(WWW)}/explore/${noteID}?xsec_token=${encodeURIComponent(xsecToken || "")}&xsec_source=pc_search`;
  const res = await rawFetch("GET", url, {
    "User-Agent": UA,
    Accept: "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
    "Accept-Language": ACCEPT_LANGUAGE_BIZ,
    Referer: WWW + "/",
  });
  if (/^https?:\/\/[^/?]+\/404\b/.test(res.url)) {
    throw new ApiError("xhs: 笔记不存在或暂时无法浏览", res.status, -510);
  }
  const mark = "window.__INITIAL_STATE__=";
  const i = res.text.indexOf(mark);
  if (i < 0) return null;
  const js = res.text.slice(i + mark.length, res.text.indexOf("</script>", i))
    .replace(/([:\[,])undefined(?=[,\]}])/g, "$1null")
    .replace(/new Set\(\[[^\]]*\]\)/g, "[]");
  const note = safeJSON(js)?.note?.noteDetailMap?.[noteID]?.note;
  return note ? snakeKeys(note) : null;
}

function snakeKeys(v: any): any {
  if (Array.isArray(v)) return v.map(snakeKeys);
  if (!v || typeof v !== "object") return v;
  const out: Record<string, any> = {};
  for (const [k, x] of Object.entries(v)) {
    out[k.replace(/([a-z0-9])([A-Z])/g, (_, a, b) => a + "_" + b.toLowerCase())] = snakeKeys(x);
  }
  return out;
}

export function logoutSession(): void {
  bootedAt = 0;
  bootPromise = null;
  for (const k of [K_A1, K_LOADTS, K_SEQ, K_SIGN_COUNT, K_WEB_BUILD, K_DSL, K_DSL_TS, K_DSLLT,
    K_B1, K_GID, K_WEBSSK, K_USER_ID, K_NICKNAME, K_PRIV, K_ABID,
    K_TIGA_TS, K_WEBPROFILE_OK, K_LOGIN_B1, K_FP_READY, "__session_authenticated"]) {
    kvSet(k, null);
  }
  host.clearCookies();
}
