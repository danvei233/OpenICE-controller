import type { EndpointDocs,ConfigField,SidebarEntry,WebPage } from "./model";
export type Route = { method: string; path: string; enabled: boolean; docs?:EndpointDocs };
export type Plugin = { id: string | number; package: string; name: string; version: string; author: string; description: string; types: string[]; dependencies: Record<string, string>; routes: Route[]; functions: {name: string; input: unknown; output: unknown; docs?:EndpointDocs}[]; status: string; error?: string; enabled: boolean; project_url?:string; license?:string; logo_digest?:string; config_schema?:ConfigField[]; web?:WebPage; web_pages?:WebPage[]; sidebar?:SidebarEntry[]; web_revision?:string };
export const pluginPages = (plugin: Plugin): WebPage[] => plugin.web_pages ?? (plugin.web ? [plugin.web] : []);
export type Log = {time: string; package: string; level: string; message: string};
export type Host = {debug: boolean; platform: string; version?: string};
const proofKey = "openice.session.v1";
function sessionHeaders(): Record<string,string> {
  // Vite development proxies to the loopback kernel running with --debug.
  if(import.meta.env.DEV && import.meta.env.VITE_OPENICE_DEBUG_API) return {};
  const proof=sessionStorage.getItem(proofKey);
  if(!proof) throw new Error("请从 OPENICE 启动器打开此工作区");
  return {"X-Openice-Session":proof};
}

export class APIError extends Error {
  constructor(message:string, public readonly field?:string, public readonly reason?:string){super(message);}
}

export async function request<T>(path: string, method = "GET", data?: unknown): Promise<T> {
  const response = await fetch(path, {
    method, credentials: "same-origin", cache: "no-store", redirect: "error",
    headers: {...(path.startsWith("/api/v1/") ? sessionHeaders() : {}), ...(data === undefined ? {} : { "Content-Type": "application/json" })},
    body: data === undefined ? undefined : JSON.stringify(data)
  });
  const raw = await response.text();
  let value;
  try { value = raw ? JSON.parse(raw) : undefined; } catch {
    if (!response.ok) throw new Error("请求失败（HTTP " + response.status + "）");
    throw new Error("服务返回了无效的 JSON");
  }
  if (!response.ok) throw new APIError(value?.error || "请求失败（HTTP " + response.status + "）",value?.field,value?.reason);
  return value;
}

export const api = <T>(path: string, method = "GET", value?: unknown) => request<T>("/api/v1/" + path, method, value);
export const pluginPath = (p: Plugin, endpoint: string) => "plugins/" + encodeURIComponent(p.package) + "/" + endpoint;
export const errText = (e: unknown) => e instanceof Error ? e.message : String(e);
export function running(p: Pick<Plugin, "status">) { return /^(running|active|ready|started|online|loaded)$/i.test(p.status); }
export function stateLabel(p: Pick<Plugin, "status" | "enabled" | "error">) {
  if (p.status === "blocked") return "等待依赖";
  if (p.error || /^(failed|error|crashed)$/i.test(p.status)) return "故障";
  if (running(p)) return "运行中";
  const labels: Record<string,string> = { stopped:"已停止", disabled:"已停用", starting:"启动中", pending:"等待中", blocked:"等待依赖", discovered:"已发现", installed:"已安装" };
  return labels[(p.status || "").toLowerCase()] || (p.status || (p.enabled ? "已启用" : "已停用"));
}

export async function startSession() {
  if(import.meta.env.DEV && import.meta.env.VITE_OPENICE_DEBUG_API) return;
  const ticket = new URLSearchParams(location.hash.slice(1)).get("ticket");
  if (ticket) {
    // Remove the capability from browser history before rendering the page.
    history.replaceState(null, "", location.pathname + location.search);
    sessionStorage.removeItem(proofKey);
    const response=await request<{proof:string}>("/session", "POST", {ticket});
    if(typeof response?.proof!=="string" || !response.proof) throw new Error("会话校验失败，请重新打开控制台");
    sessionStorage.setItem(proofKey,response.proof);
  }
}

// Reads the server's named SSE logs over fetch so both the cookie and origin's
// session proof are sent, including when reconnecting. Frames may span chunks.
export async function readLogStream(signal:AbortSignal, connected:()=>void, log:(l:Log)=>void) {
  const res=await fetch("/api/v1/events",{headers:{...sessionHeaders(),Accept:"text/event-stream"},credentials:"same-origin",cache:"no-store",redirect:"error",signal});
  if(!res.ok || !res.body || !res.headers.get("content-type")?.startsWith("text/event-stream")) throw new Error("日志连接失败");
  const reader=res.body.getReader(), decoder=new TextDecoder();
  connected();
  let pending="";
  try {
    while(!signal.aborted) {
      const {value,done}=await reader.read();
      if(done)break;
      pending+=decoder.decode(value,{stream:true});
      for(;;){
        const index=/\r?\n\r?\n/.exec(pending);
        if(!index)break;
        const frame=pending.slice(0,index.index), lines=frame.split(/\r?\n/);
        pending=pending.slice(index.index+index[0].length);
        if(!lines.some(l=>l.replace(/^event:\s?/, "")==="log" && l.startsWith("event:")))continue;
        try {
          const data=JSON.parse(lines.filter(l=>l.startsWith("data:")).map(l=>l.replace(/^data: ?/,"")).join("\n"));
          if(typeof data?.message==="string") log(data);
        } catch { /* Skip malformed frames. */ }
      }
      if(pending.length>131072)throw new Error("日志帧过大");
    }
  } finally { await reader.cancel().catch(()=>{}); reader.releaseLock(); }
}
