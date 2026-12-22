// plugin.ts — 小红书（XHS）插件入口。
// 实现 MyDouyin 插件契约：homeFeed/browseCatalog/suggest/detail/episodes/
// resolveEpisode/resolvePlayable/authStatus/importCookie/logout/qrStart/qrPoll。
// 签名与协议细节见 crypto.ts / sign.ts / api.ts 与 docs/xhs-web-signing-spec.md。

import {
  EDITH, SO, WWW, UA, IMAGE_REFERER,
  signedRequest, ensureSession, ensureQRSession, authStatus as apiAuthStatus,
  importCookie as apiImportCookie, logoutSession, currentA1, ApiError,
  qrCreate, qrUserinfo, qrFinalize, debugProbe, notePageCard,
} from "./api";
import {
  Bytes, utf8, randBytes, bytesToHex, x25519PublicKey,
} from "./crypto";
import { LOGIN_ENV, buildXs, buildXsCommon, buildTraceHeaders, mnsSign } from "./sign";

declare const host: {
  config(): { baseUrl: string; proxyUrl: string; direct: boolean };
  md5Hex(message: string): string;
  randomHex(numBytes: number): string;
  nowMillis(): number;
  kvGet(key: string): string | undefined;
  kvSet(key: string, value: string | null | undefined): void;
  cacheGet?(key: string, reserve?: boolean): string;
  cacheSet?(key: string, value: string): void;
  getCookieHeader(rawUrl: string): string;
  importCookie(rawCookie: string, targetUrl?: string): void;
  clearCookies(): void;
};

// ---------- 契约类型（与 internal/plugin/types.go 对齐） ----------

export interface CatalogCard {
  id: string;
  work_id?: string;
  title: string;
  content_kind?: string;
  year?: number;
  area?: string;
  language?: string;
  genres?: string[];
  actors?: string[];
  directors?: string[];
  poster_url?: string;
  backdrop_url?: string;
  remarks?: string;
  description?: string;
  heat_value?: number;
  score?: string;
  playable?: boolean;
  poster_aspect?: number; // 封面宽/高，瀑布流按它排
  avatar_url?: string;    // 作者头像
  author_id?: string;     // 作者，点开主页用（带 xsec_token 才能看别人的笔记）
  author_token?: string;
}

export interface FeedSection {
  id: string;
  type?: string;
  title: string;
  subtitle?: string;
  cards: CatalogCard[];
}

export interface HomeFeed {
  sections: FeedSection[];
  next_cursor?: string;
  has_more?: boolean;
}

export interface BrowseQuery {
  query?: string;
  kind?: string;
  genre?: string;
  area?: string;
  year?: string;
  sort?: string;
  page?: number;
  limit?: number;
  filters?: Record<string, string>;
}

export interface BrowsePage {
  cards: CatalogCard[];
  page: number;
  has_more: boolean;
}

export interface Suggestion {
  label: string;
  subtitle?: string;
  variant_id?: string;
  playable?: boolean;
}

export interface GalleryImage {
  url: string;
  mime?: string;
  width?: number;
  height?: number;
}

export interface WorkDetail {
  card: CatalogCard;
  description?: string;
  current_episode_count?: number;
  total_episode_count?: number;
  episode_progress_text?: string;
  images?: GalleryImage[];
  variants?: Array<{ id: string; title: string; remarks?: string }>;
  social?: NoteSocial;
}

// NoteUser：@ 到的人或评论作者，token 是打开其主页要带的 xsec_token。
export interface NoteUser {
  id: string;
  name: string;
  token?: string;
}

function noteUsers(list: any): NoteUser[] | undefined {
  const out: NoteUser[] = [];
  for (const u of Array.isArray(list) ? list : []) {
    const id = trimStr(u?.user_id || u?.userId), name = trimStr(u?.nickname || u?.nick_name);
    if (id && name) out.push({ id, name, token: trimStr(u?.xsec_token || u?.xsecToken) || undefined });
  }
  return out.length ? out : undefined;
}

// NoteSocial：笔记页右栏要的作者、时间地点、话题、互动数和自己的互动状态。
export interface NoteSocial {
  author_id?: string;
  author_name?: string;
  author_avatar?: string;
  author_token?: string;
  at_users?: NoteUser[];  // 正文里 @ 的人
  time_text?: string;
  location?: string;
  tags?: string[];
  likes?: number;
  collects?: number;
  comments?: number;
  shares?: number;
  liked?: boolean;
  collected?: boolean;
  following?: boolean;
}

export interface EpisodeItem {
  id: string;
  number: number;
  track?: string;
  key?: string;
  title: string;
  token: string;
  playback_count?: number;
}

export interface EpisodePage {
  episodes: EpisodeItem[];
  offset: number;
  limit: number;
  total_count: number;
  has_more: boolean;
}

export interface LineOption {
  id: string;
  provider_id: string;
  label: string;
  url: string;
  url_kind: string;
  backup_urls?: string[];
  resolve_required?: boolean;
  preference_weight?: number;
  quality?: string;
}

export interface EpisodeResolve {
  episode_id: string;
  episode_token: string;
  display_name?: string;
  episode_number?: number;
  prev_episode_token?: string;
  next_episode_token?: string;
  lines: LineOption[];
}

export interface ResolvedStream {
  stream_url: string;
  url_kind: string;
  lines: LineOption[];
  provider_id?: string;
  label?: string;
  headers?: Record<string, string>;
}

export interface ShortDramaItem {
  card: CatalogCard;
  playback_entry: {
    episode_id: string;
    token: string;
    display_name?: string;
    episode_number?: number;
    provider_id?: string;
    play_from?: string;
    resolve_required?: boolean;
  };
}

export interface ShortDramaFeed {
  items: ShortDramaItem[];
  next_cursor?: string;
  has_more?: boolean;
}

// 与 internal/plugin/types.go AuthInfo 的 JSON 键对齐（signed_in）
export interface AuthInfo {
  signed_in: boolean;
  is_guest?: boolean;
  user_id?: string;
  nickname?: string;
}

// ---------- 常量 ----------

const IMAGE_FORMATS = ["jpg", "webp", "avif"];

// manifest「频道」筛选项 value → homefeed category
// 网页版「发现」顶部的频道，顺序与 id 照 www.xiaohongshu.com/explore 的
// __INITIAL_STATE__.feed.channels（2026-12-17 抓取）。
const HOME_CATEGORIES: Record<string, string> = {
  home: "homefeed_recommend",
  fashion: "homefeed.fashion_v3",
  food: "homefeed.food_v3",
  cosmetics: "homefeed.cosmetics_v3",
  movie: "homefeed.movie_and_tv_v3",
  career: "homefeed.career_v3",
  love: "homefeed.love_v3",
  household: "homefeed.household_product_v3",
  gaming: "homefeed.gaming_v3",
  travel: "homefeed.travel_v3",
  fitness: "homefeed.fitness_v3",
  video: "homefeed.video_v3",
};

// ---------- 工具 ----------

function trimStr(v: unknown): string {
  return typeof v === "string" ? v.trim() : "";
}

function parseFlexibleInt(v: unknown): number {
  const n = typeof v === "number" ? v : typeof v === "string" ? parseInt(v, 10) : NaN;
  return Number.isFinite(n) ? Math.trunc(n) : 0;
}

function parseCount(v: unknown): number {
  if (typeof v === "number") return Math.trunc(v);
  const s = trimStr(v);
  if (!s) return 0;
  const m = /^(\d+(?:\.\d+)?)\s*([wW万千kKmM亿]?)/.exec(s);
  if (!m) return parseInt(s, 10) || 0;
  const n = parseFloat(m[1]);
  const unit = m[2];
  const mult = unit === "w" || unit === "万" ? 1e4
    : unit === "k" ? 1e3
    : unit === "m" || unit === "M" ? 1e6
    : unit === "亿" ? 1e8
    : 1;
  return Math.trunc(n * mult);
}

function kvGet(k: string): string {
  return host.kvGet(k) || "";
}
function kvSet(k: string, v: string): void {
  host.kvSet(k, v);
}

// xhs 作品 id 编码：xhs:<noteID>:<xsecToken>（token 可含 base64 字符）
export function encodeNoteID(noteID: string, xsecToken?: string): string {
  const base = "xhs:" + noteID;
  return xsecToken ? base + ":" + encodeURIComponent(xsecToken) : base;
}

export function decodeNoteID(id: string): { noteID: string; xsecToken?: string } {
  const s = trimStr(id);
  if (!s.startsWith("xhs:")) return { noteID: s };
  const rest = s.slice(4);
  const i = rest.indexOf(":");
  if (i < 0) return { noteID: rest };
  const noteID = rest.slice(0, i);
  let token = rest.slice(i + 1);
  try { token = decodeURIComponent(token); } catch { /* keep */ }
  return { noteID, xsecToken: token };
}

// ---------- note → card ----------

function firstStreamURL(obj: any): string {
  if (!obj || typeof obj !== "object") return "";
  const stream = obj.stream || {};
  for (const key of Object.keys(stream)) {
    const arr = stream[key];
    if (Array.isArray(arr)) {
      for (const item of arr) {
        if (item && typeof item === "object") {
          const u = trimStr(item.masterUrl || item.master_url || item.url);
          if (u) return u;
        }
      }
    }
  }
  return "";
}

// imageTraceToken 提取 ci.xiaohongshu.com 无签名原图 token 路径。
// 与上游 Spider_XHS get_note_no_water_img 对齐：
//   notes_pre_post/<id>!spec → notes_pre_post/<id>（保留目录段）
//   spectrum/<hash>/<id>     → <hash>/<id>（保留最后两段）
//   其他                     → 文件名（去 !spec 与 ?query）
function imageTraceToken(rawURL: string): string {
  const url = trimStr(rawURL);
  if (!url) return "";
  const cut = (s: string): string => s.split("!")[0].split("?")[0];
  if (url.includes("notes_pre_post/")) {
    // 海外存储的图路径前面多一段区域（如 oss-sg/notes_pre_post/…），去掉它 ci 会回 404（2026-12-17 实测）
    const region = /\/(oss-[a-z0-9]+)\/notes_pre_post\//.exec(url);
    const rest = url.split("notes_pre_post/")[1] || "";
    const id = cut(rest);
    return id ? (region ? region[1] + "/" : "") + "notes_pre_post/" + id : "";
  }
  if (url.includes("/spectrum/")) {
    const segs = url.split("?")[0].split("!")[0].split("/");
    if (segs.length >= 2) {
      const tail = cut(segs[segs.length - 1]);
      const pre = segs[segs.length - 2];
      if (pre && tail) return pre + "/" + tail;
    }
  }
  if (url.includes(".jpg")) {
    const segs = url.split("?")[0].split("!")[0].split("/");
    if (segs.length >= 3) {
      const tail = segs.slice(-3).join("/");
      return cut(tail);
    }
  }
  const segs = url.split("/");
  const last = cut(segs[segs.length - 1] || "");
  return last.includes(".") || last.length > 8 ? last : "";
}

// 打不开的列表条目（2026-12-18 实测）：推荐流和频道每隔几页混进一批 8 篇 ID 中段是 00000002 的
// 笔记（正常的是 00000000），带着它们自己的 xsec_token 也是 /feed 回 461、网页跳「账号异常」
// （300011），24 篇全是；搜索结果里还夹着 UUID 或纯数字 ID 的非笔记条目。点开前者还会让账号
// 被当成异常，所以列表里不显示，详情也不去请求。
function openableNoteID(id: string): boolean {
  return /^[0-9a-f]{24}$/.test(id) && id.slice(8, 16) !== "00000002";
}

function noteToCard(idRaw: unknown, item: any, fromDetail = false): CatalogCard | null {
  if (!item || typeof item !== "object") return null;
  const noteID = trimStr(item.id || item.note_id || idRaw);
  if (!noteID || !fromDetail && !openableNoteID(noteID)) return null;
  const xsec = trimStr(item.xsec_token);
  const nc = item.note_card || item.noteCard || item;
  const type = trimStr(nc.type || item.model_type); // video | normal
  const isVideo = type === "video";
  // 详情 /feed 给 title；homefeed 的 note_card 只给 display_title（2026-12-17 线上实测）
  const title = trimStr(nc.title) || trimStr(nc.display_title) || trimStr(nc.desc).slice(0, 48) || "小红书笔记";
  const desc = trimStr(nc.desc);
  const user = nc.user || {};
  const author = trimStr(user.nickname || user.nick_name);
  const interact = nc.interact_info || {};
  const liked = parseCount(interact.liked_count);

  let poster = "";
  const cover = nc.cover || {};
  let shape = cover;
  if (isVideo) {
    const video = nc.video || item.video;
    poster = firstStreamURL(video) || trimStr(cover.url_default || cover.url);
    // 列表有时自带流，但不含完整正文和互动状态，只供解析播放使用。
    if (!fromDetail && video && videoStreamLines({ video }).length && !cachedNote(noteID, true)) {
      cacheNote(noteID, { video, title }, kvGet(NOTE_EPOCH), true);
    }
  } else {
    const img = (nc.image_list || [])[0];
    poster = trimStr(img?.url_default || img?.url) || trimStr(cover.url_default || cover.url);
    if (img && trimStr(img.url_default || img.url)) shape = img;
  }
  const w = parseFlexibleInt(shape.width), h = parseFlexibleInt(shape.height);

  const card: CatalogCard = {
    id: encodeNoteID(noteID, xsec),
    title,
    description: desc || undefined,
    poster_url: poster || undefined,
    heat_value: liked || undefined,
    actors: author ? [author] : undefined,
    remarks: isVideo ? "视频" : "图文",
    playable: true,
    poster_aspect: w > 0 && h > 0 ? Math.round((w / h) * 1000) / 1000 : undefined,
    avatar_url: trimStr(user.avatar || user.image) || undefined,
    author_id: trimStr(user.user_id || user.userId) || undefined,
    author_token: trimStr(user.xsec_token || user.xsecToken) || undefined,
  };
  if (!isVideo) card.content_kind = "gallery";
  return card;
}

// ---------- 请求封装（带会话引导与错误映射） ----------

async function signedJSON(
  method: string,
  api: string,
  opts: Parameters<typeof signedRequest>[2] = {},
): Promise<any> {
  await ensureSession();
  return signedRequest(method, api, opts);
}

function mapErr(e: unknown): Error {
  if (e instanceof ApiError) {
    if (e.verify) {
      return new Error("xhs: 触发人机验证，请在浏览器或手机 App 完成验证后重试，或导入登录态 Cookie");
    }
    if (e.code === -406) return new Error("xhs: 签名版本过旧，请升级插件");
    if (e.code === -104) return new Error("xhs: 搜索需要登录，请导入登录态 Cookie");
    return e;
  }
  return e instanceof Error ? e : new Error(String(e));
}

// ---------- 首页推荐（grid） ----------

function homefeedBody(category: string, cursor: string): Record<string, unknown> {
  // 上游 get_homefeed_recommend 浏览器实抓体（键序固定）
  return {
    category,
    cursor_score: cursor || "",
    num: 20,
    refresh_type: cursor ? 3 : 1,
    note_index: 0,
    unread_begin_note_id: "",
    unread_end_note_id: "",
    unread_note_count: 0,
    image_formats: IMAGE_FORMATS,
    search_key: "",
    need_num: 18,
    need_filter_image: false,
  };
}

export async function homeFeed(cursor: string): Promise<HomeFeed> {
  const raw = await signedJSON("POST", "/api/sns/web/v1/homefeed", {
    data: homefeedBody(HOME_CATEGORIES.home, cursor),
  }).catch((e) => { throw mapErr(e); });
  const items: any[] = Array.isArray(raw?.items) ? raw.items : [];
  const cards: CatalogCard[] = [];
  for (const it of items) {
    const c = noteToCard(it.id, it);
    if (c) cards.push(c);
  }
  return {
    sections: cards.length ? [{ id: "home", title: "推荐", cards }] : [],
    next_cursor: trimStr(raw?.cursor_score) || undefined,
    has_more: raw?.has_more !== false,
  };
}

// ---------- 短 feed（视频流） ----------

export async function shortDramaFeed(_sort: string, cursor: string, limit: number): Promise<ShortDramaFeed> {
  const raw = await signedJSON("POST", "/api/sns/web/v1/homefeed", {
    data: homefeedBody(HOME_CATEGORIES.video, cursor),
  }).catch((e) => { throw mapErr(e); });
  const items: any[] = Array.isArray(raw?.items) ? raw.items : [];
  const out: ShortDramaItem[] = [];
  for (const it of items) {
    const type = trimStr(it.model_type || it?.note_card?.type);
    if (type !== "video") continue;
    const c = noteToCard(it.id, it);
    if (!c) continue;
    out.push({
      card: c,
      playback_entry: {
        episode_id: c.id,
        token: c.id,
        display_name: c.title,
        episode_number: 1,
      },
    });
  }
  return {
    items: out.slice(0, Math.max(1, limit)),
    next_cursor: trimStr(raw?.cursor_score) || undefined,
    has_more: raw?.has_more !== false,
  };
}

// ---------- 搜索/目录 ----------

const SORT_MAP: Record<string, string> = {
  "": "general",
  general: "general",
  latest: "time_descending",
  hot: "popularity_descending",
  comments: "comment_descending",
  collects: "collect_descending",
};

function searchBody(q: BrowseQuery): Record<string, unknown> {
  const page = Math.max(1, q.page || 1);
  const noteType = q.filters?.note_type === "video" ? 1
    : q.filters?.note_type === "image" ? 2
    : 0;
  const sort = SORT_MAP[q.sort || "general"] || "general";
  return {
    keyword: q.query || "",
    page,
    // 只认网页同款的 20：宿主按 24 一页要，服务端回 0 条且 has_more=false（2026-12-18 实测）。
    page_size: 20,
    search_id: searchID(),
    sort,
    note_type: noteType,
    ext_flags: [],
    geo: "",
    image_formats: IMAGE_FORMATS,
    session_id: host.kvGet("xhs_session_uuid") || newSessionUUID(),
  };
}

function searchID(): string {
  const b36 = "0123456789abcdefghijklmnopqrstuvwxyz";
  const t = (Date.now() * 65536 + Math.floor(Math.random() * 65536)).toString(36);
  let pad = "";
  while (t.length + pad.length < 18) {
    pad += b36[Math.floor(Math.random() * 36)];
  }
  return "2" + (t + pad).slice(0, 18);
}

function newSessionUUID(): string {
  const b = randBytes(16);
  b[6] = (b[6] & 0x0f) | 0x40;
  b[8] = (b[8] & 0x3f) | 0x80;
  const h = bytesToHex(b);
  const u = `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}`;
  host.kvSet("xhs_session_uuid", u);
  return u;
}

// 无关键词的目录页（「频道」tab）：按 filters.category 取对应 homefeed。
// 目录契约只回传整数页码，所以每页的 cursor_score 存进 kv（各 worker 共享），
// 下一页按页码取回；取不到（实例重建）就停在这里，不拿首页冒充下一页。
async function categoryFeedPage(categoryKey: string, page: number): Promise<BrowsePage> {
  const category = HOME_CATEGORIES[categoryKey] || HOME_CATEGORIES.home;
  const cursorKey = (p: number) => `xhs_feed_cursor:${category}:${p}`;
  const cursor = page > 1 ? kvGet(cursorKey(page)) : "";
  if (page > 1 && !cursor) return { cards: [], page, has_more: false };
  const raw = await signedJSON("POST", "/api/sns/web/v1/homefeed", {
    data: homefeedBody(category, cursor),
  }).catch((e) => { throw mapErr(e); });
  const cards = (Array.isArray(raw?.items) ? raw.items : [])
    .map((it: any) => noteToCard(it.id, it))
    .filter((c: CatalogCard | null): c is CatalogCard => !!c);
  const next = trimStr(raw?.cursor_score);
  if (next) kvSet(cursorKey(page + 1), next);
  return { cards, page, has_more: raw?.has_more !== false && !!next };
}

// 频道（左侧栏）：发现（顶部按 category 分频道）、视频，登录后多一个「我」
// （笔记/收藏/点赞）。频道的列表都走 browseCatalog，kind 是频道 id。
const EXPLORE_CHANNEL = {
  id: "explore", title: "发现", kind: "grid",
  filters: [{
    key: "category", label: "频道",
    options: [
      ["home", "推荐"], ["fashion", "穿搭"], ["food", "美食"], ["cosmetics", "彩妆"], ["movie", "影视"],
      ["career", "职场"], ["love", "情感"], ["household", "家居"], ["gaming", "游戏"], ["travel", "旅行"],
      ["fitness", "健身"],
    ].map(([value, label]) => ({ value, label })),
  }],
};
const VIDEO_CHANNEL = { id: "video", title: "视频", kind: "short_feed" };
const ME_CHANNEL = {
  id: "me", title: "我", kind: "grid",
  filters: [{
    key: "tab", label: "我的",
    options: [["notes", "笔记"], ["collect", "收藏"], ["like", "点赞"]].map(([value, label]) => ({ value, label })),
  }],
};

export async function channels(): Promise<any[]> {
  const signedIn = (await apiAuthStatus()).authenticated;
  return signedIn ? [EXPLORE_CHANNEL, VIDEO_CHANNEL, ME_CHANNEL] : [EXPLORE_CHANNEL, VIDEO_CHANNEL];
}

// 「我」的三栏：网页个人页的笔记/收藏/点赞，游标分页（cursor 同样按页码存 kv）。
const ME_APIS: Record<string, string> = {
  notes: "/api/sns/web/v1/user_posted",
  collect: "/api/sns/web/v2/note/collect/page",
  like: "/api/sns/web/v1/note/like/page",
};

async function myNotesPage(tab: string, page: number): Promise<BrowsePage> {
  const api = ME_APIS[tab] || ME_APIS.notes;
  let uid = kvGet("sess_user_id");
  if (!uid) uid = (await apiAuthStatus()).userId || "";
  if (!uid) throw new Error("xhs: 请先登录小红书");
  const cursorKey = (p: number) => `xhs_me_cursor:${api}:${p}`;
  const cursor = page > 1 ? kvGet(cursorKey(page)) : "";
  if (page > 1 && !cursor) return { cards: [], page, has_more: false };
  const data = await signedJSON("GET", api, {
    query: { num: 30, cursor, user_id: uid, image_formats: IMAGE_FORMATS.join(",") },
  }).catch((e) => { throw mapErr(e); });
  const cards = (Array.isArray(data?.notes) ? data.notes : [])
    .map((n: any) => noteToCard(n.note_id || n.id, n))
    .filter((c: CatalogCard | null): c is CatalogCard => !!c);
  const next = trimStr(data?.cursor);
  if (next) kvSet(cursorKey(page + 1), next);
  return { cards, page, has_more: !!data?.has_more && !!next };
}

// 「视频」：网页的 homefeed.video_v3。访客拿到过空列表（2026-12-17 开发版实测，没有报错），
// 这时改从推荐流里挑视频笔记，之后几页也接着翻推荐流（kv 记住走的是哪条）。
const VIDEO_FROM_HOME = "xhs_video_from_home";

async function videoFeedPage(page: number): Promise<BrowsePage> {
  if (page === 1) kvSet(VIDEO_FROM_HOME, "");
  if (kvGet(VIDEO_FROM_HOME) !== "1") {
    const pg = await categoryFeedPage("video", page);
    if (pg.cards.length || page > 1) return pg;
    kvSet(VIDEO_FROM_HOME, "1");
  }
  const pg = await categoryFeedPage("home", page);
  return { ...pg, cards: pg.cards.filter((c) => c.content_kind !== "gallery") };
}

// 别人的主页：list 是 user:<id>:<xsec_token>，网页同款 user_posted（xsec_source=pc_note），
// cursor 按页码存 kv。
async function userPostedPage(list: string, page: number): Promise<BrowsePage> {
  const [, uid, token] = list.split(":");
  if (!uid) return { cards: [], page, has_more: false };
  const cursorKey = (p: number) => `xhs_user_cursor:${uid}:${p}`;
  const cursor = page > 1 ? kvGet(cursorKey(page)) : "";
  if (page > 1 && !cursor) return { cards: [], page, has_more: false };
  const data = await signedJSON("GET", "/api/sns/web/v1/user_posted", {
    query: { num: 30, cursor, user_id: uid, image_formats: IMAGE_FORMATS.join(","), xsec_token: token || "", xsec_source: "pc_note" },
  }).catch((e) => { throw mapErr(e); });
  const cards = (Array.isArray(data?.notes) ? data.notes : [])
    .map((n: any) => noteToCard(n.note_id || n.id, n))
    .filter((c: CatalogCard | null): c is CatalogCard => !!c);
  const next = trimStr(data?.cursor);
  if (next) kvSet(cursorKey(page + 1), next);
  return { cards, page, has_more: !!data?.has_more && !!next };
}

// userProfile：主页头部，网页同款 user/otherinfo。
export interface UserProfile {
  id: string;
  name: string;
  avatar?: string;
  red_id?: string;
  location?: string;
  desc?: string;
  follows?: number;
  fans?: number;
  liked?: number;
  following?: boolean;
}

export async function userProfile(userID: string): Promise<UserProfile> {
  const d = await signedJSON("GET", "/api/sns/web/v1/user/otherinfo", { query: { target_user_id: userID } })
    .catch((e) => { throw mapErr(e); });
  const b = d?.basic_info || {};
  const count = (type: string) => parseCount((d?.interactions || []).find((x: any) => x?.type === type)?.count);
  const fs = trimStr(d?.extra_info?.fstatus); // none | follows | both | fans
  return {
    id: userID,
    name: trimStr(b.nickname) || "小红书用户",
    avatar: trimStr(b.imageb || b.images) || undefined,
    red_id: trimStr(b.red_id) || undefined,
    location: trimStr(b.ip_location) || undefined,
    desc: trimStr(b.desc) || undefined,
    follows: count("follows") || undefined,
    fans: count("fans") || undefined,
    liked: count("interaction") || undefined,
    following: fs === "follows" || fs === "both" || undefined,
  };
}

export async function browseCatalog(q: BrowseQuery): Promise<BrowsePage> {
  const query = trimStr(q.query);
  const page = Math.max(1, q.page || 1);
  const list = trimStr(q.filters?.list);
  if (!query && list.startsWith("user:")) return userPostedPage(list, page);
  if (!query && q.kind === "me") return myNotesPage(trimStr(q.filters?.tab), page);
  if (!query && q.kind === "video") return videoFeedPage(page);
  if (!query) return categoryFeedPage(trimStr(q.filters?.category), page);
  const data = await signedJSON("POST", "/api/sns/web/v2/search/notes", {
    host: SO,
    data: searchBody(q),
  }).catch((e) => { throw mapErr(e); });
  const items: any[] = Array.isArray(data?.items) ? data.items : [];
  const cards: CatalogCard[] = [];
  for (const it of items) {
    const c = noteToCard(it.id, it);
    if (c) cards.push(c);
  }
  return {
    cards,
    page,
    has_more: data?.has_more !== false && cards.length > 0,
  };
}

export async function suggest(prefix: string): Promise<Suggestion[]> {
  const kw = trimStr(prefix);
  if (!kw) return [];
  // 上游实抓：搜索关键词建议走 edith /api/sns/web/v1/search/recommend?keyword=
  const data = await signedJSON("GET", "/api/sns/web/v1/search/recommend", {
    query: { keyword: kw },
  }).catch(() => null);
  const root = data?.data || data || {};
  const list: any[] = Array.isArray(root.sug_items) ? root.sug_items
    : Array.isArray(root.suggestions) ? root.suggestions
    : [];
  return list.slice(0, 12).map((s: any) => ({
    label: trimStr(s.text || s.name || s.label || s.value || s),
    playable: true,
  })).filter((s: Suggestion) => s.label);
}

// ---------- 详情 ----------

// 宿主在 worker 间共享最近 40 条。旧版宿主仍用原来的单槽，避免无限增长。
const NOTE_EPOCH = "xhs_notes_epoch";
const NOTE_CACHE_TTL_MS = 5 * 60 * 1000;

function resetNotes(): void {
  kvSet(NOTE_EPOCH, host.randomHex(8));
  if (host.cacheSet) host.cacheSet("", "");
  else kvSet("xhs_last_note", "");
}

function cachedNote(id: string, playback: boolean, reserve = false): any {
  const raw = host.cacheGet ? host.cacheGet(id, reserve) : kvGet("xhs_last_note");
  if (!raw) return null;
  const hit = JSON.parse(raw);
  if (hit.id !== id || hit.epoch !== kvGet(NOTE_EPOCH) || Date.now() - hit.at >= NOTE_CACHE_TTL_MS) return null;
  return hit.preview && !playback ? null : hit.nc;
}

function cacheNote(id: string, nc: any, epoch: string, preview = false): void {
  if (epoch !== kvGet(NOTE_EPOCH)) return;
  const raw = JSON.stringify({ id, epoch, at: Date.now(), preview, nc });
  if (host.cacheSet) host.cacheSet(id, raw);
  else kvSet("xhs_last_note", raw);
}

async function fetchNoteCard(noteID: string, xsecToken?: string, playback = false): Promise<any> {
  // 先查列表或详情。未命中才等同笔记的在途请求，拿到加载权时再查一次。
  const hit = cachedNote(noteID, playback) || cachedNote(noteID, playback, true);
  if (hit) return hit;
  if (!openableNoteID(noteID)) throw new Error("xhs: 这条笔记打不开（不是正常的笔记地址）");
  const epoch = kvGet(NOTE_EPOCH);
  const body: Record<string, unknown> = {
    source_note_id: noteID,
    image_formats: IMAGE_FORMATS,
    extra: { need_body_topic: "1" },
    xsec_source: "pc_search",
  };
  if (xsecToken) body.xsec_token = xsecToken;
  let nc: any = null;
  try {
    const data = await signedJSON("POST", "/api/sns/web/v1/feed", { data: body });
    const item = Array.isArray(data?.items) ? data.items[0] : null;
    nc = item?.note_card || item || null;
  } catch (e) {
    if (e instanceof ApiError && e.verify) {
      nc = await notePageCard(noteID, xsecToken).catch((pe) => {
        if (pe instanceof ApiError && pe.code === -510) throw pe;
        return null;
      });
    }
    if (!nc) throw mapErr(e);
  }
  if (nc) cacheNote(noteID, nc, epoch);
  return nc;
}

// ciImageURL：ci 节点的无水印 JPEG，长边限制在 2560 以内（imageView2/2 只缩小、不放大）。
// 原图可以到 4080×4400，超过桌面端解码上限 16M 像素就显示不出来（2026-12-17 实测）。
function ciImageURL(token: string): string {
  return `https://ci.xiaohongshu.com/${token}?imageView2/2/w/2560/h/2560/format/jpeg`;
}

function imageListOf(nc: any): GalleryImage[] {
  const out: GalleryImage[] = [];
  const list: any[] = Array.isArray(nc?.image_list) ? nc.image_list : [];
  for (const img of list) {
    let url = trimStr(img?.url_default || img?.url);
    const stream = firstStreamURL(img); // live 图（实况照片）
    if (!url && img?.info_list) {
      for (const info of img.info_list) {
        const u = trimStr(info?.url);
        if (u) { url = u; break; }
      }
    }
    // 已知形状重建为 ci.xiaohongshu.com 无水印永久链（notes_pre_post/spectrum/.jpg 三段）；
    // 其他形状直接保留原始 url_default（浏览器同款签名 webp），避免裸 token 重建 404。
    const srcURL = url || trimStr(img?.info_list?.[0]?.url);
    const rebuildable = /notes_pre_post\/|\/spectrum\/|\.jpg/.test(srcURL);
    if (rebuildable) {
      const token = imageTraceToken(srcURL);
      if (token) {
        url = ciImageURL(token);
      }
    }
    if (!url && stream) url = stream;
    if (!url) continue;
    out.push({
      url,
      width: img?.width ? parseFlexibleInt(img.width) : undefined,
      height: img?.height ? parseFlexibleInt(img.height) : undefined,
    });
  }
  return out;
}

export async function detail(workID: string): Promise<WorkDetail> {
  const { noteID, xsecToken } = decodeNoteID(workID);
  const nc = await fetchNoteCard(noteID, xsecToken);
  if (!nc) throw new Error("xhs: 笔记不存在或已删除");
  const isVideo = trimStr(nc.type) === "video";
  const card = noteToCard(noteID, { note_card: nc, model_type: nc.type, id: noteID, xsec_token: xsecToken }, true);
  if (!card) throw new Error("xhs: 笔记解析失败");
  card.id = encodeNoteID(noteID, xsecToken || trimStr(nc?.share_info?.xsec_token));

  const desc = trimStr(nc.desc);
  const tags: any[] = Array.isArray(nc.tag_list) ? nc.tag_list : [];
  const tagNames = tags.map((t: any) => trimStr(t.name)).filter(Boolean);
  const user = nc.user || {};
  const interact = nc.interact_info || {};

  const detail: WorkDetail = {
    card: { ...card, title: trimStr(nc.title) || card.title, description: desc || card.description },
    description: desc || undefined,
  };
  if (isVideo) {
    detail.current_episode_count = 1;
    detail.total_episode_count = 1;
    const dur = parseFlexibleInt(nc?.video?.duration);
    if (dur > 0) {
      const mm = Math.floor(dur / 60);
      const ss = dur % 60;
      detail.episode_progress_text = `${mm}:${String(ss).padStart(2, "0")}`;
    }
    const vlines = videoStreamLines(nc);
    detail.variants = [{ id: "video", title: "视频", remarks: vlines[0]?.label || "原画" }];
  } else {
    detail.images = imageListOf(nc);
    if (!detail.images.length) {
      const c = trimStr(nc?.cover?.url_default || nc?.cover?.url);
      if (c) detail.images = [{ url: c }];
    }
  }
  if (tagNames.length) {
    detail.card.genres = tagNames.slice(0, 8);
  }
  const like = parseCount(interact.liked_count);
  const cm = parseCount(interact.comment_count);
  const fav = parseCount(interact.collected_count);
  const share = parseCount(interact.share_count);
  const relation = trimStr(interact.relation);
  detail.social = {
    author_id: trimStr(user.user_id || user.userId) || undefined,
    author_name: trimStr(user.nickname || user.nick_name) || undefined,
    author_avatar: trimStr(user.avatar || user.image) || undefined,
    time_text: fmtCommentTime(parseFlexibleInt(nc.time)) || undefined,
    location: trimStr(nc.ip_location) || undefined,
    tags: tagNames.length ? tagNames : undefined,
    likes: like || undefined,
    collects: fav || undefined,
    comments: cm || undefined,
    shares: share || undefined,
    liked: interact.liked === true || undefined,
    collected: interact.collected === true || undefined,
    following: interact.followed === true || relation === "follows" || relation === "both" || undefined,
    author_token: trimStr(user.xsec_token || user.xsecToken) || undefined,
    at_users: noteUsers(nc.at_user_list),
  };
  if (like || cm || fav) {
    const parts = [`${fmtCount(like)} 赞`, `${fmtCount(cm)} 评论`, `${fmtCount(fav)} 收藏`];
    if (share) parts.push(`${fmtCount(share)} 转发`);
    detail.card.remarks = parts.join(" · ");
  }
  return detail;
}

function fmtCount(n: number): string {
  if (n >= 1e4) return (n / 1e4).toFixed(1).replace(/\.0$/, "") + "万";
  return String(n);
}

export async function episodes(workID: string, offset: number, limit: number): Promise<EpisodePage> {
  return {
    episodes: offset === 0 ? [{
      id: workID,
      number: 1,
      title: "播放",
      token: workID,
    }] : [],
    offset,
    limit,
    total_count: 1,
    has_more: false,
  };
}

export async function allEpisodes(workID: string): Promise<EpisodeItem[]> {
  return [{
    id: workID,
    number: 1,
    title: "播放",
    token: workID,
  }];
}

// ---------- 播放 ----------

// EF5 同时有带 AAC 的 MP4 和仅有视频轨的 fMP4，后者的主备地址都没有声音。
// 老版 MP4 可能整个缺失音轨字段，和明确的零值分开处理。
function audioRank(s: any): number {
  const codec = trimStr(s.audio_codec || s.audioCodec).toLowerCase();
  const stats = [s.audio_bitrate ?? s.audioBitrate, s.audio_channels ?? s.audioChannels, s.audio_duration ?? s.audioDuration];
  if (stats.some(v => v === 0 || v === "0")) return 0;
  if (/^(aac|he-aac|mp4a)/.test(codec)) return 2;
  if (codec) return codec === "mp3" ? 1 : 0;
  if (trimStr(s.format).toLowerCase() === "fmp4" && !stats.some(v => Number(v) > 0)) return 0;
  return 1;
}

function streamTierHeight(s: any): number {
  const w = parseFlexibleInt(s.width), h = parseFlexibleInt(s.height);
  let dim = w && h ? Math.min(w, h) : h || w;
  if (!dim) {
    const desc = trimStr(s.quality_type || s.qualityType || s.stream_desc || s.streamDesc || s.definition || s.quality).toUpperCase();
    if (/4K|2160/.test(desc)) dim = 2160;
    else if (/2K|1440/.test(desc)) dim = 1440;
    else if (/1080|FHD|FULL_?HD/.test(desc)) dim = 1080;
    else if (/720|\bHD\b/.test(desc)) dim = 720;
    else if (/540/.test(desc)) dim = 540;
    else if (/480|\bSD\b/.test(desc)) dim = 480;
    else if (/360/.test(desc)) dim = 360;
  }
  if (dim >= 2100 && dim <= 2200) return 2160;
  if (dim >= 1400 && dim <= 1480) return 1440;
  if (dim >= 1040 && dim <= 1120) return 1080;
  if (dim >= 700 && dim <= 740) return 720;
  return dim;
}

function videoStreamLines(nc: any): LineOption[] {
  const video = nc?.video || {};
  const streams = video.media?.stream || video.stream || {};
  const candidates: { height: number; audio: number; codec: number; bitrate: number; urls: string[] }[] = [];
  for (const key of Object.keys(streams)) {
    if (!Array.isArray(streams[key])) continue;
    for (const s of streams[key]) {
      if (!s) continue;
      const audio = audioRank(s);
      if (!audio) continue;
      const urls = [trimStr(s.master_url || s.masterUrl || s.url)].filter(Boolean);
      const backups = s.backup_urls || s.backupUrls;
      if (Array.isArray(backups)) {
        for (const b of backups) {
          const u = trimStr(typeof b === "string" ? b : b?.url);
          if (u && !urls.includes(u)) urls.push(u);
        }
      }
      if (!urls.length) continue;
      const codec = trimStr(s.video_codec || s.videoCodec || key).toLowerCase();
      candidates.push({
        height: streamTierHeight(s),
        audio,
        codec: /^(ef4|h264|avc|avc1)/.test(codec) ? 2 : /^(ef5|h265|hevc|hvc1|hev1)/.test(codec) ? 1 : 0,
        bitrate: parseFlexibleInt(s.video_bitrate || s.avg_bitrate || s.avgBitrate || s.bitrate),
        urls,
      });
    }
  }
  // 同档优先兼容音视频，再比码率。档位本身就是稳定的选线 ID。
  candidates.sort((a, b) => b.height - a.height || b.audio - a.audio || b.codec - a.codec || b.bitrate - a.bitrate);
  const lines: LineOption[] = [];
  const seen = new Set<string>();
  let maxHeight = 0;
  for (const c of candidates) {
    const h = c.height;
    const id = h ? `${h}p` : "auto";
    if (seen.has(c.urls[0]) || lines[lines.length - 1]?.id === id) continue;
    for (const u of c.urls) seen.add(u);
    if (h > maxHeight) maxHeight = h;
    lines.push({
      id, provider_id: id, quality: id,
      label: h === 2160 ? "4K" : h === 1440 ? "2K" : h ? `${h}P` : "自动",
      url: c.urls[0], backup_urls: c.urls.slice(1), url_kind: "mp4",
      // 菜单始终按清晰度排序，默认先选带 AAC 的 H.264/HEVC。
      preference_weight: c.audio * 2 + (c.codec ? 1 : 0),
    });
  }
  const key = trimStr(video.consumer?.origin_video_key || video.origin_video_key);
  if (key) {
    const originURL = `https://sns-video-qc.xhscdn.com/${key}`;
    if (!lines.length) {
      lines.push({
        id: "origin", provider_id: "origin", quality: "origin", label: "原画",
        url: originURL, url_kind: "mp4",
      });
    } else if (maxHeight < 1080 && !seen.has(originURL)) {
      lines.unshift({
        id: "origin", provider_id: "origin", quality: "origin", label: "原画",
        url: originURL, url_kind: "mp4",
        preference_weight: 5,
      });
    }
  }
  return lines;
}

function bestLine(lines: LineOption[]): LineOption {
  return lines.reduce((a, b) => (b.preference_weight || 0) > (a.preference_weight || 0) ? b : a);
}

export async function resolveEpisode(episodeToken: string): Promise<EpisodeResolve> {
  const { noteID, xsecToken } = decodeNoteID(episodeToken);
  const nc = await fetchNoteCard(noteID, xsecToken, true);
  if (!nc) throw new Error("xhs: 笔记不存在或已删除");
  const lines = videoStreamLines(nc);
  if (!lines.length) throw new Error("xhs: 未找到可播放的视频流");
  return {
    episode_id: episodeToken,
    episode_token: episodeToken,
    display_name: trimStr(nc.title) || "小红书视频",
    episode_number: 1,
    lines,
  };
}

export async function resolveLine(ticket: string): Promise<LineOption> {
  return bestLine((await resolveEpisode(ticket)).lines);
}

export async function resolvePlayable(episodeToken: string, providerID: string): Promise<ResolvedStream> {
  const ep = await resolveEpisode(episodeToken);
  const pick = (providerID && ep.lines.find((l) => l.provider_id === providerID)) || bestLine(ep.lines);
  if (!pick?.url) throw new Error("xhs: 未解析到播放地址");
  return {
    stream_url: pick.url,
    lines: ep.lines,
    url_kind: pick.url_kind || "mp4",
    provider_id: pick.provider_id,
    label: pick.label,
    headers: {
      Referer: IMAGE_REFERER,
      "User-Agent": UA,
    },
  };
}

// ---------- 会话 ----------

export async function authStatus(): Promise<AuthInfo> {
  const s = await apiAuthStatus();
  return {
    signed_in: s.authenticated,
    is_guest: s.guest || undefined,
    user_id: s.userId,
    nickname: s.nickname,
  };
}

export async function importCookie(raw: string): Promise<void> {
  await apiImportCookie(raw);
  resetNotes();
}

export function logout(): void {
  logoutSession();
  resetNotes();
}

// ---------- 扫码登录（qr_login 契约） ----------

// qrStart/qrPoll 走签名 API：创建二维码 → 轮询 codeStatus → 登录落地 cookie。
export interface QRSession {
  qrId: string;
  code: string;
}

// 扫码会话放 kv 而不是模块变量：宿主是 worker 池，每个 worker 各有一份 JS 全局，
// qrPoll 落到另一个 worker 时模块变量是空的，会误报「已过期」。
const QR_KEY = "xhs_qr_session";

// confirmedPolls：手机确认后已经试过几轮收尾；verifyPolls：连续触发风控验证次数。
type ActiveQR = { id: string; qrId: string; code: string; expiresAt: number; confirmedPolls?: number; verifyPolls?: number };

// 手机确认后最多等这么多轮（宿主每 2 秒一轮）让账号会话到位，再不到就告诉用户。
const QR_CONFIRM_POLLS = 6;
const QR_VERIFY_POLLS = 2;

const QR_HINT = "可用 小红书 App 或 微信 扫码登录";

function loadQR(): ActiveQR | null {
  try {
    return JSON.parse(kvGet(QR_KEY) || "null");
  } catch {
    return null;
  }
}

function clearQR(): void {
  kvSet(QR_KEY, "");
}

export async function qrStart(): Promise<{ session_id: string; qr_url: string; expires_in_sec: number; hint: string }> {
  await ensureQRSession();
  const qr = await qrCreate().catch((e) => { throw mapErr(e); });
  const sessionID = "xhs-qr-" + host.randomHex(8);
  const active: ActiveQR = { id: sessionID, qrId: qr.qrId, code: qr.code, expiresAt: Date.now() + 180000 };
  kvSet(QR_KEY, JSON.stringify(active));
  return {
    session_id: sessionID,
    qr_url: qr.url || qr.code,
    expires_in_sec: 180,
    hint: qr.deviceLimit ? "电脑设备登录超限，之前的登录已失效。" + QR_HINT : QR_HINT,
  };
}

export async function qrPoll(sessionID: string): Promise<{ status: string; message?: string; account?: string }> {
  const active = loadQR();
  if (!active || active.id !== sessionID || Date.now() > active.expiresAt) {
    return { status: "expired", message: "二维码已过期，请刷新" };
  }
  const { qrId, code } = active;
  const { status: codeStatus, session, verify } = await qrUserinfo(qrId, code).catch(() => ({ status: -1, session: "", verify: false }));
  if (verify) {
    const vp = (active.verifyPolls || 0) + 1;
    if (vp >= QR_VERIFY_POLLS) {
      clearQR();
      return { status: "failed", message: "小红书要求先完成安全验证，暂时不能在这里扫码登录。请刷新二维码重试，或改用「导入 Cookie」" };
    }
    kvSet(QR_KEY, JSON.stringify({ ...active, verifyPolls: vp }));
    return { status: "waiting", message: "轮询失败（可能人机验证），重试中…" };
  }
  if (codeStatus === 2) {
    let err: any = null;
    const done = await qrFinalize(qrId, code, session).catch((e) => { err = e; return false; });
    const polls = (active.confirmedPolls || 0) + 1;
    if (!done && !err && polls < QR_CONFIRM_POLLS) {
      kvSet(QR_KEY, JSON.stringify({ ...active, confirmedPolls: polls }));
      return { status: "scanned", message: "已确认，正在登录…" };
    }
    clearQR();
    if (!done) {
      const why = err ? String(err?.message || err).slice(0, 120)
        : "手机上已确认，但小红书没有下发登录态（可能触发了风控）";
      return { status: "failed", message: `${why}。请刷新二维码重试，或改用「导入 Cookie」` };
    }
    resetNotes();
    const a = await apiAuthStatus();
    return { status: "confirmed", account: a.nickname || a.userId || "已登录" };
  }
  if (codeStatus === 3) {
    clearQR();
    return { status: "expired", message: "二维码已过期，请刷新" };
  }
  if (codeStatus === 1) {
    return { status: "scanned", message: "已扫码，请在手机上确认" };
  }
  if (codeStatus < 0) {
    return { status: "waiting", message: "轮询失败（可能人机验证），重试中…" };
  }
  return { status: "waiting", message: "等待扫码…" };
}

// ---------- 评论 ----------

export interface CommentItem {
  id: string;
  author: string;
  avatar?: string;
  text: string;
  time_text?: string;
  location?: string;
  like_count?: number;
  liked?: boolean;
  reply_count?: number;
  pinned?: boolean;
  is_author?: boolean;
  images?: string[];
  author_id?: string;
  author_token?: string;
  at_users?: NoteUser[];
  replies?: CommentReplyItem[];   // 一级评论下网页直接显示的前几条回复
  reply_cursor?: string;
  reply_has_more?: boolean;
}

export interface CommentReplyItem extends CommentItem {
  reply_to?: string;
}

export interface CommentsPage {
  comments: CommentItem[];
  cursor?: string;
  has_more?: boolean;
  root_id?: string;
  replies?: CommentReplyItem[];
  reply_cursor?: string;
  reply_has_more?: boolean;
}

function fmtCommentTime(ms: number): string {
  if (!ms) return "";
  const sec = ms > 1e12 ? ms / 1000 : ms;
  const d = new Date(sec * 1000);
  const now = Date.now();
  const diffDays = Math.floor((now - d.getTime()) / 86400000);
  const yyyy = d.getFullYear(), mm = String(d.getMonth() + 1).padStart(2, "0"), dd = String(d.getDate()).padStart(2, "0");
  if (diffDays <= 0) {
    const hh = String(d.getHours()).padStart(2, "0"), mi = String(d.getMinutes()).padStart(2, "0");
    return `${hh}:${mi}`;
  }
  if (diffDays < 7) return `${diffDays} 天前`;
  return `${yyyy}-${mm}-${dd}`;
}

function commentImagesOf(c: any): string[] | undefined {
  const out: string[] = [];
  const pics: any[] = Array.isArray(c?.pictures) ? c.pictures : [];
  for (const p of pics) {
    const u = trimStr(p?.url_default || p?.url || p?.info_list?.[0]?.url);
    if (!u) continue;
    const src = u;
    if (/notes_pre_post\/|\/spectrum\/|\.jpg/.test(src)) {
      const token = imageTraceToken(src);
      if (token) {
        out.push(ciImageURL(token));
        continue;
      }
    }
    out.push(u);
  }
  return out.length ? out : undefined;
}

function mapComment(c: any): CommentItem | null {
  if (!c || typeof c !== "object") return null;
  const id = trimStr(c.id);
  if (!id) return null;
  const ui = c.user_info || {};
  const out: CommentItem = {
    id,
    author: trimStr(ui.nickname) || "小红书用户",
    avatar: trimStr(ui.avatar || ui.image) || undefined,
    text: trimStr(c.content),
    time_text: fmtCommentTime(parseFlexibleInt(c.create_time)),
    location: trimStr(c.ip_location) || undefined,
    like_count: parseCount(c.like_count) || undefined,
    liked: c.liked === true || undefined,
    reply_count: parseCount(c.sub_comment_count) || undefined,
    pinned: c.sticky === true || undefined,
    is_author: false,
    images: commentImagesOf(c),
    author_id: trimStr(ui.user_id) || undefined,
    author_token: trimStr(ui.xsec_token) || undefined,
    at_users: noteUsers(c.at_users),
  };
  return out;
}

// interact：点赞 / 收藏笔记、关注作者，on=false 是取消。接口照网页版（与开源 xhs 客户端一致）：
// note/like|dislike {note_oid}、note/collect {note_id}、note/uncollect {note_ids}、
// user/follow|unfollow {target_user_id}。workID 是笔记卡 id；follow 用笔记作者。
export async function interact(workID: string, action: string, on: boolean): Promise<void> {
  if (!(await apiAuthStatus()).authenticated) throw new Error("xhs: 请先登录小红书");
  const { noteID, xsecToken } = decodeNoteID(workID);
  let api = "", data: Record<string, unknown> = {};
  switch (action) {
    case "like":
      api = on ? "/api/sns/web/v1/note/like" : "/api/sns/web/v1/note/dislike";
      data = { note_oid: noteID };
      break;
    case "collect":
      api = on ? "/api/sns/web/v1/note/collect" : "/api/sns/web/v1/note/uncollect";
      data = on ? { note_id: noteID } : { note_ids: noteID };
      break;
    case "follow": {
      // 主页上的关注直接给 user:<id>；笔记页上的关注是关注这篇的作者
      const uid = workID.startsWith("user:") ? workID.slice(5).split(":")[0]
        : trimStr((await fetchNoteCard(noteID, xsecToken))?.user?.user_id);
      if (!uid) throw new Error("xhs: 找不到作者");
      api = on ? "/api/sns/web/v1/user/follow" : "/api/sns/web/v1/user/unfollow";
      data = { target_user_id: uid };
      break;
    }
    default:
      throw new Error("xhs: 不支持的操作 " + action);
  }
  await signedJSON("POST", api, { data }).catch((e) => { throw mapErr(e); });
  resetNotes(); // 关注会同时改变同一作者的多条笔记
}

export interface CollectionBoard {
  id: string;
  name: string;
  count?: number;
  private?: boolean;
}

// collectionBoards：读取当前登录账号的自定义收藏夹（专辑 / board）。
// 接口 GET /api/sns/web/v1/board/user?user_id=<uid>&page=1&num=30。
export async function collectionBoards(): Promise<CollectionBoard[]> {
  const auth = await apiAuthStatus();
  if (!auth.authenticated) throw new Error("xhs: 请先登录小红书");
  const uid = trimStr(kvGet("sess_user_id")) || trimStr(auth.userId);
  if (!uid) throw new Error("xhs: 无法获取当前账号信息");
  const data = await signedJSON("GET", "/api/sns/web/v1/board/user", {
    query: { user_id: uid, page: 1, num: 30 },
  }).catch((e) => { throw mapErr(e); });
  const rawList = Array.isArray(data?.boards) ? data.boards
    : Array.isArray(data?.board_list) ? data.board_list
    : Array.isArray(data?.items) ? data.items : [];
  const out: CollectionBoard[] = [];
  const seen = new Set<string>();
  for (const b of rawList) {
    const id = trimStr(b?.id ?? b?.board_id);
    const name = trimStr(b?.name ?? b?.title);
    if (!id || !name || seen.has(id)) continue;
    seen.add(id);
    const count = parseCount(b?.total ?? b?.note_count ?? b?.count);
    const priv = b?.privacy === 1 || b?.privacy === "private" || b?.is_private === true;
    out.push({
      id,
      name,
      count: count || undefined,
      private: priv || undefined,
    });
  }
  return out;
}

// collectToBoard：收藏笔记到默认收藏（boardID 为空）或指定自定义收藏夹（boardID 非空）。
// 小红书网页端收藏到专辑时先确保笔记已收藏，再调用 /api/sns/web/v1/board/add_notes。
export async function collectToBoard(workID: string, boardID: string): Promise<void> {
  if (!(await apiAuthStatus()).authenticated) throw new Error("xhs: 请先登录小红书");
  const { noteID } = decodeNoteID(workID);
  const bid = trimStr(boardID);
  await signedJSON("POST", "/api/sns/web/v1/note/collect", {
    data: { note_id: noteID },
  }).catch((e) => { throw mapErr(e); });
  if (bid) {
    await signedJSON("POST", "/api/sns/web/v1/board/add_notes", {
      data: { board_id: bid, note_ids: [noteID] },
    }).catch((e) => { throw mapErr(e); });
  }
  resetNotes();
}

// emojis：评论和正文里 [微笑R] 这类表情名对应的图片，取自网页同款 /api/im/redmoji/detail
// （data.emoji.tabs[].collection[].emoji[] 的 image_name → image，访客也能拿，2026-12-17 实测 166 个）。
// 存 kv 一天，各 worker 共用。
const EMOJI_KEY = "xhs_redmoji";
const EMOJI_TTL_MS = 24 * 3600 * 1000;

export async function emojis(): Promise<Record<string, string>> {
  try {
    const hit = JSON.parse(kvGet(EMOJI_KEY) || "null");
    if (hit && Date.now() - hit.at < EMOJI_TTL_MS && hit.map) return hit.map;
  } catch { /* 坏缓存当没命中 */ }
  const data = await signedJSON("GET", "/api/im/redmoji/detail").catch((e) => { throw mapErr(e); });
  const map: Record<string, string> = {};
  for (const tab of data?.emoji?.tabs || []) {
    for (const col of tab?.collection || []) {
      for (const e of col?.emoji || []) {
        const name = trimStr(e?.image_name), url = trimStr(e?.image);
        if (name && url) map[name] = url;
      }
    }
  }
  if (Object.keys(map).length) kvSet(EMOJI_KEY, JSON.stringify({ at: Date.now(), map }));
  return map;
}

// comments：rootCommentID 为空取一级评论分页；非空取该楼中楼分页。
export async function comments(
  workID: string, cursor: string, rootCommentID: string, replyCursor: string,
): Promise<CommentsPage> {
  const { noteID, xsecToken } = decodeNoteID(workID);
  const formats = IMAGE_FORMATS.join(",");
  if (rootCommentID) {
    const data = await signedJSON("GET", "/api/sns/web/v2/comment/sub/page", {
      query: {
        note_id: noteID,
        root_comment_id: rootCommentID,
        num: "10",
        cursor: replyCursor || "",
        image_formats: formats,
        top_comment_id: "",
        xsec_token: xsecToken || "",
      },
    }).catch((e) => { throw mapErr(e); });
    const list: any[] = Array.isArray(data?.comments) ? data.comments : [];
    const replies: CommentReplyItem[] = [];
    for (const c of list) {
      const m = mapComment(c);
      if (!m) continue;
      const target = c.target_comment?.user_info?.nickname;
      replies.push({ ...m, reply_to: trimStr(target) || undefined });
    }
    return {
      comments: [],
      root_id: rootCommentID,
      replies,
      reply_cursor: trimStr(data?.cursor) || undefined,
      reply_has_more: data?.has_more === true,
    };
  }
  const data = await signedJSON("GET", "/api/sns/web/v2/comment/page", {
    query: {
      note_id: noteID,
      cursor: cursor || "",
      top_comment_id: "",
      image_formats: formats,
      xsec_token: xsecToken || "",
    },
  }).catch((e) => { throw mapErr(e); });
  const list: any[] = Array.isArray(data?.comments) ? data.comments : [];
  const items: CommentItem[] = [];
  for (const c of list) {
    const m = mapComment(c);
    if (!m) continue;
    // 网页在一级评论下直接列出 sub_comments，多的才「展开 N 条回复」
    const subs: any[] = Array.isArray(c.sub_comments) ? c.sub_comments : [];
    const replies: CommentReplyItem[] = [];
    for (const sc of subs) {
      const r = mapComment(sc);
      if (r) replies.push({ ...r, reply_to: trimStr(sc.target_comment?.user_info?.nickname) || undefined });
    }
    if (replies.length) {
      m.replies = replies;
      m.reply_cursor = trimStr(c.sub_comment_cursor) || undefined;
      m.reply_has_more = c.sub_comment_has_more === true || undefined;
    }
    items.push(m);
  }
  return {
    comments: items,
    cursor: trimStr(data?.cursor) || undefined,
    has_more: data?.has_more === true,
  };
}

// postComment：发表一级评论或回复（需登录态）。
export async function postComment(workID: string, text: string, targetCommentID: string): Promise<CommentItem> {
  const { noteID, xsecToken } = decodeNoteID(workID);
  const body: Record<string, unknown> = {
    note_id: noteID,
    content: trimStr(text),
    at_users: [],
  };
  if (targetCommentID) body.target_comment_id = targetCommentID;
  // post 接口的 xsec_token 走 query
  const data = await signedJSON("POST", "/api/sns/web/v1/comment/post", {
    data: body,
    query: xsecToken ? { xsec_token: xsecToken } : undefined,
  }).catch((e) => { throw mapErr(e); });
  const c = data?.comment || data;
  const m = mapComment(c);
  if (m) return m;
  return { id: trimStr(c?.id) || "", author: "我", text: trimStr(text) };
}

// ---------- 测试导出（供 Go 测试通过 moejs Hook 调；线上无调用方） ----------

export { mnsSign, packPlaintext, dsf, generateA1, webIdOf, buildB1, buildRapParam, buildXyw, LOGIN_ENV } from "./sign";
export {
  utf8, b64WithAlphabet, b64Std, b64StdDecode, b58Custom,
  crc32, crc32Str, gens9, xxHash32, xxHash32Str, murmur3_32,
  sha1Bytes, rc4, xxteaEncrypt, toWordsLE, fromWordsLE, mns0201Key,
  aes128EcbEncrypt, aes256GcmDecrypt, x25519, x25519PublicKey,
  gzipStore, uuid4, encodeGzip, desEcbEncryptZeroPad, atobLatin1, btoaLatin1,
} from "./crypto";
export { B64_XS, B64_MNS, B58_MNS0101, RAP_SBOX, AES_SBOX_STD } from "./crypto";
export { EDITH, SO, AS, WWW, UA, IMAGE_REFERER, signHeaders, ensureSession, debugProbe } from "./api";

// 与上游 sign.js signFull 同一输入的字节级对比（诊断 hook，防 keystream/pack 漂移回归）
export function cmpUpstream(): { x3: string; xs: string; xsc: string } {
  const a1 = "1a27f94e3b8kn7b3hn73orqwbq6q5knc1dvt3i29x50000924622";
  const api = "/api/sns/web/v1/login/activate";
  const data = { client_public_key_base64: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=" };
  const dataStr = JSON.stringify(data);
  const tail: number[] = [];
  const hex = "f9526767c9b581635e0744fa8415";
  for (let i = 0; i + 1 < hex.length; i += 2) tail.push(parseInt(hex.slice(i, i + 2), 16));
  const x3 = mnsSign({
    api, dataStr, a1,
    ts: 1797437500000, loadts: 1797437109487, seq: 7,
    version: 0x12345678,
    tier: "0101", envConst: 1335, envFpTail: tail,
    deviceTag: "nop",
  });
  const s = buildXs(api, data, a1, 1797437109487, 7, {
    tier: "0101", envConst: 1335, envFpTail: tail,
    deviceTag: "nop", ts: 1797437500000, version: 0x12345678,
  });
  const xsc = buildXsCommon({
    a1, webBuild: "6.64.0", b1: null, signCount: 3,
    dslPair: "null;1797230378931",
  });
  return { x3, xs: s.xS, xsc };
}

// selfTest 用固定输入跑签名，返回 {xS, xT, common}（seed 固定到秒级时间戳，xT 运行时实时）。
// 固定 version=0x12345678、ts=1792233154833、loadts=1792233150645、seq=1、envConst=1352。
export function selfTest(): { xS: string; xT: string; x3: string; common: string } {
  const api = "/api/sns/web/v1/user_posted";
  const data = { num: "30", cursor: "", user_id: "123" };
  const a1 = "1a149563c3bkarx5s4qh1a1tf5714a90ogzxleel750000223438";
  const s = buildXs(api, data, a1, 1792233150645, 1, {
    tier: "0301", envConst: 1352,
    envFpTail: [0xf9, 0x41, 0x67, 0x67, 0xc9, 0xb5, 0x81, 0x63, 0x5e, 0x07, 0x44, 0xfa, 0x84, 0x15],
    deviceTag: "a3", ts: 1792233154833, version: 0x12345678,
  });
  const common = buildXsCommon({
    a1, webBuild: "6.57.6", b1: null, signCount: 1,
    dsllt: 1792233154833, dsl: "+AbCdef0123456789ExampleDsl",
  });
  const x3 = mnsSign({
    api, dataStr: JSON.stringify(data), a1, loadts: 1792233150645, seq: 1,
    tier: "0301", envConst: 1352,
    envFpTail: [0xf9, 0x41, 0x67, 0x67, 0xc9, 0xb5, 0x81, 0x63, 0x5e, 0x07, 0x44, 0xfa, 0x84, 0x15],
    deviceTag: "a3", ts: 1792233154833, version: 0x12345678,
  });
  return { xS: s.xS, xT: s.xT, x3, common };
}

export { buildXs, buildXsCommon };
