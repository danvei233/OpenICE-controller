import { useCallback, useEffect, useState } from 'react';

export type Agent = {id:string; name:string; endpoint:string; group_id?:string|null; tags?:string[]|null; status:string; version?:string; platform?:string; last_seen?:string|null; error?:string};
export type Group = {id:string; name:string; parent_id?:string|null};
export type Docs = { summary?: string; input?: unknown; output?: unknown; examples?: unknown[] };
export type Route = {package:string; contract?:string; method:string; path:string; enabled:boolean; available:boolean; docs?:Docs};
export type Capability = {package:string; name:string; input?:unknown; output?:unknown; available:boolean; docs?:Docs};
export type Plugin = {package:string; name:string; version?:string; status:string; enabled:boolean; description?:string; error?:string; types?:string[]|null; dependencies?:Record<string,string>|null; config_schema?:unknown[]|null};
export type Contract = {name:string; description?:string; route_prefix?:string; exclusive?:boolean; unique?:boolean; built_in?:boolean; active_provider?:string; routes?:Pick<Route,'method'|'path'>[]|null; functions?:string[]|null; providers?:Pick<Plugin,'package'|'name'|'status'|'enabled'>[]|null};
export type Log = {time:string; package:string; level:string; message:string};
export type Task = {id:string; agent_id?:string; kind:string; target?:string; status:string; error?:string; created_at:string; updated_at:string};
export type Audit = {id:string; actor?:string; action:string; target:string; outcome:string; time:string};
export type VM = {id:string;name:string;os:string;state:string;vcpu:number;memory_gib:number;disk_gib:number;last_action?:string;last_action_at?:string};

export class APIError extends Error {
  constructor(message:string, readonly status:number, readonly code?:string) { super(message); }
}
export const errorText = (error:unknown) => error instanceof Error ? error.message : String(error);
export const segment = encodeURIComponent;
export const agentPath = (id:string, suffix?:string) => `agents/${segment(id)}${suffix ? `/${suffix}` : ''}`;
export const pluginPath = (base:string, pkg:string, suffix:string) => `${base}${base ? '/' : ''}plugins/${segment(pkg)}/${suffix}`;

export type APIClient = <T = void>(path:string,method?:string,data?:unknown,signal?:AbortSignal)=>Promise<T>;
export const api:APIClient = (path,method,data,signal)=>request(path,method,data,signal);
export const consoleClient = (token:string):APIClient => (path,method,data,signal)=>request(path,method,data,signal,token);

async function request<T>(path:string, method='GET', data?:unknown, signal?:AbortSignal, consoleToken?:string):Promise<T> {
  const response = await fetch(`/api/v1/${path}`, {
    method, signal, credentials:consoleToken===undefined?'same-origin':'omit', cache:'no-store', redirect:'error',
    headers:{Accept:'application/json', ...(consoleToken===undefined?{}:{Authorization:`Console ${consoleToken}`}), ...(data === undefined ? {} : {'Content-Type':'application/json'})},
    body:data === undefined ? undefined : JSON.stringify(data),
  });
  const raw = await response.text();
  let value;
  try { value = raw ? JSON.parse(raw) : undefined; }
  catch { if (response.ok) throw new Error('服务返回了无效的 JSON。'); }
  if (!response.ok) {
    if (response.status === 401 && path !== 'session' && consoleToken===undefined) window.dispatchEvent(new Event('openice-session-expired'));
    const problem = value?.error;
    throw new APIError(problem?.message || (typeof problem === 'string' ? problem : '') || `请求失败（HTTP ${response.status}）`, response.status, problem?.code);
  }
  return value as T;
}

export function useResource<T>(path:string, interval?:number, client:APIClient=api) {
  const [resource,setResource] = useState<{data?:T;error?:unknown;pending:boolean}>({pending:true});
  const [serial,bump] = useState(0);
  const reload = useCallback(() => bump(n=>n+1), []);
  useEffect(() => {
    let active = true;
    let controller:AbortController|undefined;
    const load = (manual:boolean) => {
      if (controller || (!manual && document.hidden)) return;
      controller = new AbortController();
      if (manual) setResource(old=>({...old,error:undefined,pending:true}));
      client<T>(path,'GET',undefined,controller.signal).then(
        data => { if (active) setResource({data,pending:false}); },
        error => { if (active) setResource(old=>({data:old.data,error,pending:false})); },
      ).finally(()=>{controller=undefined;});
    };
    load(true);
    const timer = interval ? window.setInterval(()=>load(false),interval) : undefined;
    return () => { active=false; controller?.abort(); window.clearInterval(timer); };
  },[path,serial,interval,client]);
  return {...resource,reload};
}

export const formatTime = (value?:string|null) => {
  if (!value || value.startsWith('0001-')) return '—';
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : new Intl.DateTimeFormat('zh-CN',{month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit',second:'2-digit',hourCycle:'h23'}).format(date);
};
export const rawRoute = (r:Route) => {
  const base = `/p/${r.package}`;
  return r.path.startsWith(`${base}/`) ? r.path.slice(base.length) : r.path;
};
export const labelsFrom = (value:string) => [...new Set(value.split(/[,，、\n]/).map(tag=>tag.trim()).filter(Boolean))];
export const contains = (value:string, ...parts:(string|undefined|null)[]) => {
  const q = value.trim().toLocaleLowerCase();
  return !q || parts.filter(Boolean).join(' ').toLocaleLowerCase().includes(q);
};
