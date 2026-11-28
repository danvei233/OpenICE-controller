import { useEffect, useRef, useState, type FormEvent } from "react";
import { createRoot } from "react-dom/client";
import { Activity, ArrowDownToLine, ArrowRight, Blocks, Check, ChevronRight, CircleAlert, Command, Cpu, FileSliders, Hash, Layers3, ListFilter, ListTree, Network, Package, Pause, Play, Radio, RefreshCw, Search, SlidersHorizontal, Terminal, X } from "lucide-react";
import { Button } from "@openai/apps-sdk-ui/components/Button";
import { api, errText, pluginPath, readLogStream, running, startSession, stateLabel, type Host, type Log, type Plugin, type Route } from "./api";
import "./style.css";

function Chip({p}: {p: Plugin}) {
  return <span className={"chip " + (p.error ? "fault" : running(p) ? "on" : "off")}><i/>{stateLabel(p)}</span>;
}
function Empty({text, hint}: {text: string; hint?: string}) {
  return <div className="empty"><Layers3 size={22}/><strong>{text}</strong>{hint && <span>{hint}</span>}</div>;
}

function Inspector({p, catalog, refresh}: {p: Plugin; catalog: Plugin[]; refresh: () => Promise<void>}) {
  const [tab, setTab] = useState("详情");
  const [working, setWorking] = useState(false);
  const [feedback, setFeedback] = useState("");
  const [bad, setBad] = useState(false);
  const [cascade, setCascade] = useState(false);
  const [config, setConfig] = useState("");
  const [saved, setSaved] = useState("");
  const [loaded, setLoaded] = useState(false);
  const [retry, setRetry] = useState(0);
  useEffect(() => {
    let live = true;
    if (tab === "配置" && !loaded) {
      api<object>(pluginPath(p, "config")).then(data => {
        if (live) { const s=JSON.stringify(data ?? {},null,2); setConfig(s); setSaved(s); setLoaded(true); }
      }).catch(e => { if(live) {setFeedback(errText(e)); setBad(true);} });
    }
    return () => { live = false; };
  }, [tab,p.package,loaded,retry]);
  async function action(fn: () => Promise<void>, message: string) {
    setWorking(true); setFeedback("");
    try { await fn(); await refresh(); setBad(false); setFeedback(message); }
    catch(e) { setBad(true); setFeedback(errText(e)); }
    finally { setWorking(false); }
  }
  const core = p.package === "core";
  const dependants = catalog.filter(x => x.enabled && Object.hasOwn(x.dependencies ?? {}, p.package));
  const state = (enabled: boolean, cascadeStop=false) => action(async () => {
    await api(pluginPath(p,"state"), "PUT", {enabled,cascade:cascadeStop}); setCascade(false);
  }, enabled ? "插件已启用" : "插件已停用");
  const routeState = (r:Route) => action(async () => {
    await api(pluginPath(p,"route"), "PUT", {...r,enabled:!r.enabled});
  }, r.enabled ? "路由已关闭" : "路由已开启");
  const save = () => action(async () => {
    let data; try {data=JSON.parse(config);} catch {throw Error("JSON 格式有误，请检查引号、逗号和括号。");}
    if (!data || typeof data !== "object" || Array.isArray(data)) throw Error("配置应为 JSON 对象。");
    await api(pluginPath(p,"config"),"PUT",data); const formatted=JSON.stringify(data,null,2);setConfig(formatted);setSaved(formatted);
  }, "配置已保存");
  const spec = (v:unknown) => typeof v === "string" ? v : JSON.stringify(v);
  return <>
    <div className="identity"><div className="plugin-glyph big"><Blocks size={22}/></div><div><h3>{p.name || p.package}</h3><code>{p.package}</code></div></div>
    <div className="plugin-state"><Chip p={p}/>{core ? <span className="core-note">内置宿主</span> : <button disabled={working} onClick={() => {setFeedback(""); if(p.enabled && dependants.length) setCascade(true); else void state(!p.enabled);}}>{p.enabled ? "停用插件" : "启用插件"} <ChevronRight size={12}/></button>}</div>
    {cascade && <div className="cascade" role="alert"><strong>联动停用插件</strong><p>运行中的直接依赖方：{dependants.map(d=>d.name || d.package).join("、")}。继续将一并停用依赖链。</p><div><button disabled={working} onClick={()=>void state(false,true)}>确认停用</button><button onClick={()=>setCascade(false)}>取消</button></div></div>}
    <div className="tabs" aria-label="插件检查项">{["详情","路由","函数","依赖","配置"].map(t=><button key={t} className={t===tab?"selected":""} aria-pressed={t===tab} onClick={()=>{setTab(t); setFeedback("");}}>{t}</button>)}</div>
    <div className="details">
      {tab==="详情" && <><h4>基本信息</h4><dl>{[["版本",p.version],["作者",p.author],["类型",(p.types??[]).join(" · ")],["标识",p.id]].map(([k,v])=><div key={k}><dt>{k}</dt><dd>{v ?? "—"}</dd></div>)}</dl><h4>插件说明</h4><p>{p.description || "作者尚未填写说明。"}</p>{p.error && <div className="warning">{p.error}</div>}</>}
      {tab==="路由" && <><h4>注册路由 <em>{p.routes?.length || 0}</em></h4>{(p.routes??[]).map(r=><div className="record" key={r.method+" "+r.path}><div><b className="verb">{r.method}</b><code>{r.path}</code></div><button type="button" className={"toggle "+(r.enabled ? "checked":"")} role="switch" aria-label={r.method+" "+r.path} aria-checked={r.enabled} disabled={working || core} onClick={()=>void routeState(r)}><i/></button></div>)}{!p.routes?.length && <p>此插件尚未注册路由。</p>}</>}
      {tab==="函数" && <><h4>导出函数 <em>{p.functions?.length || 0}</em></h4>{(p.functions??[]).map(f=><div className="fn" key={f.name}><strong>ƒ <code>{f.name}</code></strong><div><span>输入</span><code>{spec(f.input) || "—"}</code></div><div><span>输出</span><code>{spec(f.output) || "—"}</code></div></div>)}{!p.functions?.length && <p>此插件尚未导出函数。</p>}</>}
      {tab==="依赖" && <><h4>依赖包 <em>{Object.keys(p.dependencies??{}).length}</em></h4>{Object.entries(p.dependencies??{}).map(([pkg,version])=><div key={pkg} className="record"><ListTree size={16}/><code>{pkg}</code><small>{version}</small></div>)}{!Object.keys(p.dependencies??{}).length && <p>此插件可以独立运行。</p>}</>}
      {tab==="配置" && <><h4>配置文件 <em>JSON</em></h4><textarea aria-label="JSON 配置" className="json" spellCheck={false} value={config} placeholder="正在读取配置…" disabled={!loaded || working || core} onChange={e=>setConfig(e.target.value)}/>{core && <p>宿主配置由启动参数管理。</p>}<div className="config-buttons">{!loaded && bad && <button onClick={()=>{setFeedback("");setRetry(v=>v+1);}}>重新读取</button>}<Button size="sm" color="secondary" variant="outline" pill={false} disabled={!loaded || config===saved || working} onClick={()=>{setConfig(saved);setFeedback("");}}>还原编辑</Button><Button size="sm" color="primary" pill={false} disabled={!loaded || config===saved || working} onClick={()=>void save()}>保存配置</Button></div></>}
      {feedback && <div className={"feedback "+(bad ? "warning":"")} role="status">{bad ? <CircleAlert size={14}/> : <Check size={14}/>} {feedback}</div>}
    </div>
  </>;
}

const maxLogs = 600;
function tail<T,>(items:T[]) { return items.slice(-maxLogs); }
function clock(value:string) { const d = new Date(value); return Number.isNaN(+d) ? value : d.toLocaleTimeString("zh-CN",{hour12:false}); }
function Console({logs, connection, active}: {logs:Log[]; connection:string; active:boolean}) {
  const [level,setLevel]=useState("全部级别"), [frozen,setFrozen]=useState<Log[] | null>(null);
  const [command,setCommand]=useState(""), [busy,setBusy]=useState(false);
  const [result,setResult]=useState<{cmd:string;text:string;failed:boolean} | null>(null);
  const field=useRef<HTMLInputElement>(null), stream=useRef<HTMLDivElement>(null), follow=useRef(true), history=useRef<string[]>([]), position=useRef(0), draft=useRef("");
  const entries=(frozen ?? logs).filter(l=>level==="全部级别" || (l.level?.toUpperCase().replace("WARNING","WARN")===level));
  useEffect(()=>{if(stream.current && follow.current) stream.current.scrollTop=stream.current.scrollHeight;},[logs,level,frozen]);
  useEffect(()=>{
    const onKey=(e:KeyboardEvent)=>{if((e.ctrlKey||e.metaKey) && e.key.toLowerCase()==="k"){e.preventDefault();field.current?.focus();}};
    window.addEventListener("keydown",onKey);return()=>window.removeEventListener("keydown",onKey);
  },[]);
  async function send(e:FormEvent) {
    e.preventDefault(); const cmd=command.trim(); if(!cmd||busy||!active) return;
    setBusy(true); history.current=[...history.current.slice(-49),cmd];position.current=history.current.length;draft.current="";
    try { const res=await api<{message:string}>("command","POST",{command:cmd});setResult({cmd,text:res.message ?? "命令已执行",failed:false});setCommand(""); }
    catch(x) {setResult({cmd,text:errText(x),failed:true});}
    finally {setBusy(false);}
  }
  return <section className="panel console">
    <div className="panel-head"><span className="panel-title"><Terminal/>运行控制台</span><span className={"live "+(connection==="在线" && !frozen?"online":"")}><i/>{frozen?"已暂停":connection==="在线"?"实时":"日志流"}</span></div>
    <div className="log-tools"><span><Activity size={14}/>事件日志</span><div><label className="level"><ListFilter size={13}/><select aria-label="日志级别" value={level} onChange={e=>setLevel(e.target.value)}>{["全部级别","DEBUG","INFO","WARN","ERROR"].map(l=><option key={l}>{l}</option>)}</select></label><button className="tool" aria-label={frozen?"恢复日志滚动":"暂停日志滚动"} title={frozen?"恢复日志滚动":"暂停日志滚动"} onClick={()=>setFrozen(frozen?null:[...logs])}>{frozen?<Play size={15}/>:<Pause size={15}/>}</button></div></div>
    <div className="stream" ref={stream} onScroll={e=>{const s=e.currentTarget; follow.current=s.scrollHeight-s.clientHeight-s.scrollTop<30;}} tabIndex={0} aria-label="事件日志">
      {entries.map((l,i)=><div className="line" key={i}><time title={l.time}>{clock(l.time)}</time><b className={"severity "+(l.level || "info").toLowerCase()}>{(l.level||"INFO").toUpperCase()}</b><div><span className="source">{l.package || "host"}</span><span className="message">{l.message}</span></div></div>)}
      {!entries.length && <div className="idle"><Radio size={25}/><strong>{level==="全部级别"?"等待运行事件":"暂无此级别的日志"}</strong><span>{level==="全部级别"?"服务和插件产生的日志会显示在这里。":"可切换级别查看其他事件。"}</span></div>}
    </div>
    <div className="stream-footer"><span><Hash size={12}/>{entries.length} 条记录</span><button onClick={()=>{follow.current=true;stream.current?.scrollTo({top:stream.current.scrollHeight});}}><ArrowDownToLine size={12}/>跳至最新</button></div>
    <div className="cli"><div className="cli-title"><b><Command size={14}/>命令行</b><kbd>Ctrl / ⌘ K</kbd></div>
      <form onSubmit={send}><Terminal size={17}/><input ref={field} aria-label="控制台命令" autoComplete="off" spellCheck={false} value={command} placeholder="输入命令，例如 help" onChange={e=>setCommand(e.target.value)} onKeyDown={e=>{
        if(e.key==="ArrowUp"||e.key==="ArrowDown"){e.preventDefault();if(position.current===history.current.length)draft.current=command; const n=Math.min(history.current.length,Math.max(0,position.current+(e.key==="ArrowUp"?-1:1)));position.current=n;setCommand(history.current[n]??draft.current);}
      }}/><Button className="run" color="primary" size="md" pill={false} type="submit" disabled={!active||!command.trim()||busy}>{busy?"执行中":"执行"}<ArrowRight size={14}/></Button></form>
      {result && <div className={"reply "+(result.failed?"warning":"")}><div><code>› {result.cmd}</code><button aria-label="收起命令结果" onClick={()=>setResult(null)}><X size={13}/></button></div><pre role="status">{result.text}</pre></div>}
    </div>
  </section>;
}

function Dashboard() {
  const [plugins,setPlugins]=useState<Plugin[]>([]), [host,setHost]=useState<Host | null>(null), [logs,setLogs]=useState<Log[]>([]);
  const [selected,setSelected]=useState(""), [search,setSearch]=useState(""), [connection,setConnection]=useState("连接中");
  const [error,setError]=useState(""), [attempt,setAttempt]=useState(0), [refreshing,setRefreshing]=useState(false);
  const refresh=async()=>{setPlugins((await api<Plugin[]>("plugins")) ?? []);};
  useEffect(()=>{
    let live=true, retry:ReturnType<typeof setTimeout> | undefined, timer:ReturnType<typeof setInterval> | undefined;
    const controller=new AbortController();
    async function connect() {
      try {await readLogStream(controller.signal,()=>{if(live)setConnection("在线");},l=>{if(live)setLogs(prev=>tail([...prev,l]));});}
      catch { /* Transient connections are retried below. */ }
      if(live){setConnection("重连中");retry=setTimeout(()=>void connect(),2000);}
    }
    (async()=>{
      setError("");setConnection("连接中"); await startSession();
      const [h,list,initial]=await Promise.all([api<Host>("status"),api<Plugin[]>("plugins"),api<Log[]>("logs")]);if(!live)return;
      setHost(h);setPlugins(list??[]);setLogs(tail(initial??[]));
      void connect();
      timer=setInterval(()=>{if(document.hidden)return;api<Plugin[]>("plugins").then(p=>{if(live)setPlugins(p??[]);}).catch(()=>{});},10000);
    })().catch(e=>{if(live){setConnection("离线");setError(errText(e));setHost(null);}});
    return()=>{live=false;controller.abort();clearTimeout(retry);clearInterval(timer);};
  },[attempt]);
  const active=plugins.find(p=>p.package===selected) ?? plugins.find(p=>p.package!=="core") ?? plugins[0];
  const visible=plugins.filter(p=>(p.package+" "+p.name).toLowerCase().includes(search.toLowerCase().trim()));
  const routes=plugins.flatMap(p=>p.routes??[]);
  const metrics=[{title:"已发现插件",english:"PLUGINS",value:plugins.length,Icon:Package},{title:"运行中插件",english:"ACTIVE",value:plugins.filter(running).length,Icon:Activity},{title:"已启用路由",english:"ROUTES",value:routes.filter(r=>r.enabled).length,Icon:Network}];
  async function reload(){setRefreshing(true);try{await refresh();setError("");}catch(e){setError(errText(e));}finally{setRefreshing(false);}}
  return <><header className="top"><div className="top-in"><div className="brand"><img src="/ice.svg" alt=""/><strong>OPEN<span>ICE</span></strong></div><span className="separator"/><span className="workspace">本地工作区</span><div className="host-state"><i className={connection==="在线"?"healthy":""}/>{connection==="在线"?"已连接":connection}</div></div></header>
    <main><div className="intro"><div><div className="eyebrow"><span/>RUNTIME WORKSPACE</div><h1>运行工作台<span>.</span></h1><p>查看插件状态、追踪运行日志，管理本地服务。</p></div><div className="host"><Cpu size={18}/><div><small>宿主环境</small><b>{host?.platform || "—"}{host && <span> / {host.debug?"调试":"标准"}模式</span>}</b></div></div></div>
    {error && <div className="banner" role="alert"><CircleAlert size={17}/><div><strong>工作区连接异常</strong><span>{error}。会话过期时请从 OPENICE 重新打开控制台。</span></div><button onClick={()=>setAttempt(n=>n+1)}>重新连接</button></div>}
    <div className="metrics">{metrics.map(({title,english,value,Icon},i)=><div className={"metric m"+i} key={title}><div className="metric-icon"><Icon size={20}/></div><div><span>{title}</span><strong>{host ? value : "—"}</strong></div><small>{english}</small></div>)}</div>
    <div className="panes"><section className="panel plugins"><div className="panel-head"><span className="panel-title"><Layers3/>插件目录</span><button className="tool" aria-label="刷新插件" title="刷新插件" disabled={refreshing || !host} onClick={()=>void reload()}><RefreshCw size={14} className={refreshing?"spin":""}/></button></div>
      <label className="search"><Search size={15}/><input aria-label="搜索插件" placeholder="搜索插件或包名" value={search} onChange={e=>setSearch(e.target.value)}/>{search && <button onClick={()=>setSearch("")} aria-label="清空搜索"><X size={12}/></button>}</label>
      <div className="list-note">插件列表<span>{visible.length.toString().padStart(2,"0")}</span></div><div className="plugin-list">{visible.map(p=><button className={"plugin-item "+(active?.package===p.package?"chosen":"")} key={p.package} aria-pressed={active?.package===p.package} onClick={()=>setSelected(p.package)}><span className="plugin-glyph"><Package size={17}/></span><div><strong>{p.name || p.package}</strong><code>{p.package}</code><Chip p={p}/></div><ChevronRight size={14} className="chevron"/></button>)}
      {!visible.length && <Empty text={search?"没有匹配的插件":host?"尚无插件":"正在连接"} hint={search?"试试包名或其他关键字。":host?"从插件目录加载后会显示在这里。":undefined}/>}</div></section>
      <Console logs={logs} connection={connection} active={!!host}/>
      <section className="panel inspector"><div className="panel-head"><span className="panel-title"><SlidersHorizontal/>插件检查器</span><FileSliders size={15} className="subtle"/></div>{active ? <Inspector key={active.package} p={active} catalog={plugins} refresh={refresh}/> : <Empty text="等待选择插件" hint="插件的配置与能力将在这里显示。"/>}</section>
    </div><footer><span><i/>OPENICE RUNTIME</span><span>本地控制台 · LOCAL CONTROL PLANE</span></footer></main></>;
}

createRoot(document.getElementById("root")!).render(<Dashboard/>);
