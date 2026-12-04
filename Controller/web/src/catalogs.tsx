import { useEffect, useRef, useState } from 'react';
import { Blocks, Braces, FileCheck2, FileText, Monitor, Network, Settings2 } from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { NativeSelect } from '@/components/ui/native-select';
import { Switch } from '@/components/ui/switch';
import { Textarea } from '@/components/ui/textarea';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { APIError, api, contains, formatTime, pluginPath, rawRoute, segment, useResource, type APIClient, type Capability, type Contract, type Docs, type Log, type Plugin, type Route, type Task, type VM } from './api';
import { vmHref } from './workspace-tabs';
import { DateCell, Empty, Field, FormSheet, Loading, Notice, Panel, Problem, Refresh, SearchBox, Status, TaskLink } from './ui';

type PendingJob = {id:string;label:string;onFinish?:()=>void};
const taskInProgress = (status:string) => ['queued','running','pending','accepted'].includes(status);
export function useJobs(client:APIClient=api,taskPrefix='tasks') {
  const current=useRef(new Set<string>());
  const [busy,setBusy]=useState<Set<string>>(new Set()), [feedback,setFeedback]=useState<{id?:string;error?:unknown;label?:string}>();
  const [pending,setPending]=useState<Map<string,PendingJob>>(new Map());
  useEffect(()=>{
    if(!pending.size)return;
    const controller=new AbortController();
    let reading=false;
    async function read() {
      if(reading||document.hidden)return;
      reading=true;
      try {
        const results=await Promise.allSettled([...pending].map(async ([key,entry])=>{
          const task=await client<Task>(`${taskPrefix}/${segment(entry.id)}`,'GET',undefined,controller.signal);
          return {key,entry,task};
        }));
        if(controller.signal.aborted)return;
        const ended=results.flatMap(result=>result.status==='fulfilled'&&!taskInProgress(result.value.task.status)?[result.value]:[]);
        if(!ended.length)return;
        for(const {key,entry,task} of ended) {
          current.current.delete(key);entry.onFinish?.();
          setFeedback(message=>message?.id!==entry.id?message:task.status==='succeeded'?
            {id:entry.id,label:`${entry.label}已完成`}:
            {id:entry.id,error:task.error||`${entry.label}${task.status==='unknown'?'结果待确认':'执行失败'}`});
        }
        setBusy(new Set(current.current));
        setPending(latest=>{const next=new Map(latest);for(const {key,entry} of ended)if(next.get(key)?.id===entry.id)next.delete(key);return next;});
      } catch { /* The task link remains available if the next refresh fails. */ }
      finally { reading=false; }
    }
    void read();
    const timer=window.setInterval(()=>void read(),1400);
    return ()=>{window.clearInterval(timer);controller.abort();};
  },[pending,client,taskPrefix]);
  async function send(key:string,path:string,method:string,body:unknown,label:string,onFinish?:()=>void) {
    if(current.current.has(key)) return;
    current.current.add(key);setBusy(new Set(current.current));
    setFeedback(undefined);
    let track=false;
    try {
      const task=await client<Task|undefined>(path,method,body);
      track=!!task?.id&&taskInProgress(task.status);
      if(track&&task) setPending(previous=>new Map(previous).set(key,{id:task.id,label,onFinish}));
      if(!track)onFinish?.();
      setFeedback({id:task?.id,label:`${label}${track?'已提交':'已完成'}`});
      return task;
    } catch(error) {setFeedback({error});throw error;}
    finally {if(!track){current.current.delete(key);setBusy(new Set(current.current));}}
  }
  return {busy,feedback,send};
}
type Jobs=ReturnType<typeof useJobs>;
export function JobNotice({jobs,taskLink=true}:{jobs:Jobs;taskLink?:boolean}) {
  const result=jobs.feedback;
  if (result?.error!==undefined) return <Problem error={result.error} actions={taskLink&&result.id&&<TaskLink id={result.id}/>}/>;
  if (!result?.label) return null;
  return <Notice>{result.label} {taskLink && result.id && <TaskLink id={result.id}/>}</Notice>;
}

function JSONView({value}:{value:unknown}) {
  return <pre className="json-view" tabIndex={0}>{typeof value==='string'?value:JSON.stringify(value,null,2)}</pre>;
}
function Reference({docs,input,output}:{docs?:Docs;input?:unknown;output?:unknown}) {
  const hasInput=docs?.input!=null||input!=null, hasOutput=docs?.output!=null||output!=null;
  if(!docs&&!hasInput&&!hasOutput)return null;
  return <details className="disclosure reference"><summary>接口说明</summary>{docs?.summary&&<p>{docs.summary}</p>}{hasInput&&<><strong>输入</strong><JSONView value={docs?.input??input}/></>}{hasOutput&&<><strong>输出</strong><JSONView value={docs?.output??output}/></>}{!!docs?.examples?.length&&<><strong>示例</strong><JSONView value={docs.examples}/></>}</details>;
}

function ConfigEditor({base,plugin,submit,close}:{base:string;plugin:Plugin;submit:(path:string,data:unknown)=>Promise<unknown>;close:()=>void}) {
  const path=pluginPath(base,plugin.package,'config');
  const resource=useResource<unknown>(path);
  const [draft,setDraft]=useState<string>();
  const value=draft??(resource.data===undefined?'':JSON.stringify(resource.data ?? {},null,2));
  return <FormSheet title={`配置 ${plugin.name || plugin.package}`} description="编辑插件的 JSON 配置。提交后可在任务与审计中查看结果。" confirm="提交配置" close={close} submit={async()=>{
    if(resource.pending || resource.error!==undefined) throw new Error('请先读取当前配置。');
    let data:unknown;try{data=JSON.parse(value);}catch{throw new Error('请输入有效的 JSON 对象。');}
    if(data===null||typeof data!=='object'||Array.isArray(data))throw new Error('请输入有效的 JSON 对象。');
    await submit(path,data);
  }}>
    {resource.pending?<Loading rows={2}/>:resource.error!==undefined?<Problem error={resource.error} retry={resource.reload}/>:<Field label="JSON 配置">{id=><Textarea id={id} name="config" className="json-editor" rows={16} value={value} onChange={e=>setDraft(e.target.value)} autoCapitalize="none" spellCheck={false}/>}</Field>}
  </FormSheet>;
}

export function Plugins({base='',jobs}:{base?:string;jobs:Jobs}) {
  const remote=!!base;
  const resource=useResource<Plugin[]>(`${base}${remote?'/':''}plugins`,8000);
  const [query,setQuery]=useState(''),[editing,setEditing]=useState<Plugin>(),[disable,setDisable]=useState<Plugin>();
  const list=resource.data??[], visible=list.filter(p=>contains(query,p.name,p.package,p.description,...(p.types??[])));
  async function modify(key:string,path:string,method:string,value:unknown,label:string) {
    await jobs.send(key,path,method,value,label,resource.reload);
  }
  return <>
    <Panel title={remote?'插件目录':'Controller 本地插件'} description={remote?`${list.length} 个插件 · 来自此 Agent`:`${list.length} 个插件 · 由 Controller 本地宿主运行`} actions={<><Refresh onClick={resource.reload} pending={resource.pending}/>{!remote && <Button size="sm" variant="outline" disabled={jobs.busy.has('scan')} onClick={()=>void modify('scan','plugins/rescan','POST',{},'重扫插件目录').catch(()=>{})}><Blocks/>重扫目录</Button>}</>}>
      <div className="filters"><SearchBox label="搜索插件或包名" value={query} onChange={setQuery}/></div>
      {resource.error!==undefined&&<Problem error={resource.error} retry={resource.reload}/>}
      {resource.pending&&resource.data===undefined?<Loading/>:visible.length?<Table><TableHeader><TableRow><TableHead>插件</TableHead><TableHead>版本</TableHead><TableHead>运行状态</TableHead><TableHead>启用</TableHead>{remote&&<TableHead className="text-right">操作</TableHead>}</TableRow></TableHeader><TableBody>{visible.map(p=>{
        const name=p.name||p.package,key=`state:${p.package}`;
        return <TableRow key={p.package}><TableCell><div className="entity stack-inline"><span className="entity-icon"><Blocks size={16}/></span><div><strong>{name}</strong><div className="cell-note code">{p.package}</div>{p.description&&<div className="cell-note wrap-note">{p.description}</div>}</div></div></TableCell><TableCell className="code">{p.version||'—'}</TableCell><TableCell><Status value={p.status}/>{p.error&&<div className="cell-note wrap-note error-text">{p.error}</div>}</TableCell><TableCell><Switch aria-label={`启用 ${name}`} checked={p.enabled} disabled={p.package==='core'||jobs.busy.has(key)} onCheckedChange={enabled=>{if(!enabled)setDisable(p);else void modify(key,pluginPath(base,p.package,'state'),'PUT',{enabled:true},'启用插件').catch(()=>{});}}/></TableCell>{remote&&<TableCell className="text-right"><Button size="sm" variant="ghost" aria-label={`配置 ${name}`} onClick={()=>setEditing(p)}><Settings2/>配置</Button></TableCell>}</TableRow>;
      })}</TableBody></Table>:<Empty title={query?'无匹配插件':'暂无插件'} detail={query?'试试其他插件名称或包名。':remote?'Agent 报告的插件会在此显示。':'安装本地插件后可重扫目录。'}/>}
    </Panel>
    {editing&&<ConfigEditor base={base} plugin={editing} close={()=>setEditing(undefined)} submit={(path,data)=>modify(`config:${editing.package}`,path,'PUT',data,'更新配置')}/>}
    {disable&&<FormSheet title={`停用 ${disable.name||disable.package}`} description="停用插件会关闭它提供的接口和函数。勾选下方选项可同时停用依赖它的插件。" confirm="停用插件" destructive close={()=>setDisable(undefined)} submit={async data=>modify(`state:${disable.package}`,pluginPath(base,disable.package,'state'),'PUT',{enabled:false,cascade:data.get('cascade')==='on'},'停用插件')}><label className="check-field"><input type="checkbox" name="cascade"/> 同时停用依赖此插件的插件</label></FormSheet>}
  </>;
}

export function Routes({base,jobs}:{base:string;jobs:Jobs}) {
  const resource=useResource<Route[]>(`${base}/routes`,8000);
  const [query,setQuery]=useState('');
  const rows=resource.data??[], visible=rows.filter(r=>contains(query,r.package,r.method,r.path,r.contract));
  return <Panel title="HTTP 路由" description="查看注册路径、接口说明和开关状态。" actions={<Refresh pending={resource.pending} onClick={resource.reload}/>}>
    <div className="filters"><SearchBox label="搜索方法、路径或插件" value={query} onChange={setQuery}/></div>
    {resource.error!==undefined&&<Problem error={resource.error} retry={resource.reload}/>}
    {resource.pending&&resource.data===undefined?<Loading/>:visible.length?<Table><TableHeader><TableRow><TableHead>方法 / 路径</TableHead><TableHead>所属插件</TableHead><TableHead>可用状态</TableHead><TableHead>路由开关</TableHead></TableRow></TableHeader><TableBody>{visible.map(r=>{
      const key=[r.package,r.method,r.path].join(':');
      return <TableRow key={key}><TableCell><Badge variant="secondary" className="method">{r.method}</Badge> <code>{r.path}</code><Reference docs={r.docs}/></TableCell><TableCell><code>{r.package}</code>{r.contract&&<div className="cell-note">契约别名 · {r.contract}</div>}</TableCell><TableCell><Status value={r.available?'online':r.enabled?'unavailable':'disabled'}/></TableCell><TableCell>{r.contract?<span className="cell-note">与插件路由联动</span>:<Switch aria-label={`${r.method} ${r.path}`} checked={r.enabled} disabled={r.package==='core'||jobs.busy.has(key)} onCheckedChange={enabled=>void jobs.send(key,pluginPath(base,r.package,'route'),'PUT',{method:r.method,path:rawRoute(r),enabled},enabled?'开启路由':'关闭路由',resource.reload).catch(()=>{})}/>}</TableCell></TableRow>;
    })}</TableBody></Table>:<Empty title={query?'无匹配路由':'暂无 HTTP 路由'} detail="Agent 上注册的 HTTP 路由会在此显示。"/>}
  </Panel>;
}

export function Functions({base}:{base:string}) {
  const resource=useResource<Capability[]>(`${base}/functions`);
  const [query,setQuery]=useState('');
  const rows=(resource.data??[]).filter(r=>contains(query,r.package,r.name,r.docs?.summary));
  return <Panel title="导出函数" description="查看插件公开的函数与输入、输出说明。" actions={<Refresh pending={resource.pending} onClick={resource.reload}/>}>
    <div className="filters"><SearchBox label="搜索函数或插件" value={query} onChange={setQuery}/></div>
    {resource.error!==undefined&&<Problem error={resource.error} retry={resource.reload}/>}
    {resource.pending&&resource.data===undefined?<Loading/>:rows.length?<Table><TableHeader><TableRow><TableHead>函数</TableHead><TableHead>所属插件</TableHead><TableHead>状态</TableHead></TableRow></TableHeader><TableBody>{rows.map(r=><TableRow key={`${r.package}:${r.name}`}><TableCell><div className="stack-inline"><Braces size={15}/><strong>{r.name}</strong></div><Reference docs={r.docs} input={r.input} output={r.output}/></TableCell><TableCell><code>{r.package}</code></TableCell><TableCell><Status value={r.available?'online':'unavailable'}/></TableCell></TableRow>)}</TableBody></Table>:<Empty title={query?'无匹配函数':'暂无导出函数'}/>}
  </Panel>;
}

export function Contracts({base}:{base:string}) {
  const resource=useResource<Contract[]>(`${base}/contracts`);
  const [query,setQuery]=useState('');
  const rows=(resource.data??[]).filter(r=>contains(query,r.name,r.description,r.active_provider,r.route_prefix,...(r.providers??[]).map(p=>p.name)));
  return <Panel title="接口契约" description="检查契约声明、当前提供者和兼容接口。" actions={<Refresh pending={resource.pending} onClick={resource.reload}/>}>
    <div className="filters"><SearchBox label="搜索契约或提供者" value={query} onChange={setQuery}/></div>
    {resource.error!==undefined&&<Problem error={resource.error} retry={resource.reload}/>}
    {resource.pending&&resource.data===undefined?<Loading/>:rows.length?<div className="contract-list">{rows.map(c=><details className="contract" key={c.name}><summary><span className="entity-icon"><FileCheck2 size={16}/></span><span className="min-w-0"><strong>{c.name}</strong><small>{c.description||c.route_prefix||'接口契约'}</small></span><Badge variant="secondary">{c.built_in?'内置':'自定义'}</Badge><span className="cell-note">{c.providers?.length??0} 个提供者</span></summary><div className="contract-body"><p>活动提供者：<code>{c.active_provider||'—'}</code></p>{!!c.providers?.length&&<div className="tags">{c.providers.map(p=><Badge variant="outline" key={p.package}>{p.name||p.package}</Badge>)}</div>}{!!c.routes?.length&&<><strong>路由</strong>{c.routes.map(r=><div key={`${r.method} ${r.path}`}><code>{r.method} {r.path}</code></div>)}</>}{!!c.functions?.length&&<><strong>函数</strong><div className="tags">{c.functions.map(f=><Badge variant="secondary" key={f}>{f}</Badge>)}</div></>}</div></details>)}</div>:<Empty title={query?'无匹配契约':'暂无接口契约'}/>}
  </Panel>;
}

export function Logs({base}:{base:string}) {
  const resource=useResource<Log[]>(`${base}/logs`,10000);
  const [query,setQuery]=useState(''),[level,setLevel]=useState('all');
  const severity=(v:string)=>(v||'INFO').toUpperCase().replace('WARNING','WARN');
  const rows=[...(resource.data??[])].reverse().filter(r=>(level==='all'||severity(r.level)===level)&&contains(query,r.package,r.message));
  return <Panel title="运行日志" description="按时间倒序显示 Agent 的近期日志。" actions={<Refresh pending={resource.pending} onClick={resource.reload}/>}>
    <div className="filters"><SearchBox label="搜索日志或插件" value={query} onChange={setQuery}/><NativeSelect aria-label="日志级别" value={level} onChange={e=>setLevel(e.target.value)}><option value="all">全部级别</option>{['DEBUG','INFO','WARN','ERROR'].map(v=><option key={v}>{v}</option>)}</NativeSelect></div>
    {resource.error!==undefined&&<Problem error={resource.error} retry={resource.reload}/>}
    {resource.pending&&resource.data===undefined?<Loading/>:rows.length?<Table><TableHeader><TableRow><TableHead>时间</TableHead><TableHead>级别</TableHead><TableHead>来源</TableHead><TableHead>消息</TableHead></TableRow></TableHeader><TableBody>{rows.map((r,i)=><TableRow key={`${r.time}:${i}`}><TableCell className="time"><DateCell raw={r.time} text={formatTime(r.time)}/></TableCell><TableCell><Badge variant={severity(r.level)==='ERROR'?'destructive':'secondary'}>{severity(r.level)}</Badge></TableCell><TableCell><code>{r.package||'host'}</code></TableCell><TableCell className="log-message">{r.message}</TableCell></TableRow>)}</TableBody></Table>:<Empty title={query||level!=='all'?'无匹配日志':'暂无运行日志'}/>}
  </Panel>;
}

export const powerActions:Record<string,string>={start:'开机',shutdown:'关机',restart:'重启',pause:'暂停',resume:'恢复',power_off:'强制关机'};
const powerByState:Record<string,string[]>={off:['start'],running:['shutdown','restart','pause','power_off'],paused:['resume','power_off']};
export function Machines({base,jobs,pluginsHref,nodeID}:{base:string;jobs:Jobs;pluginsHref:string;nodeID:string}) {
  const resource=useResource<VM[]>(`${base}/vms`,8000);
  const routes=useResource<Route[]>(`${base}/routes`,8000);
  const [confirm,setConfirm]=useState<{vm:VM;action:string}>();
  const unavailable=resource.error instanceof APIError && ([404,501].includes(resource.error.status) || resource.error.code==='CAPABILITY_UNSUPPORTED');
  const rows=unavailable?[]:resource.data??[];
  const powerAvailable=routes.error===undefined&&!!routes.data?.some(r=>r.package==='com.example.presentation'&&r.method==='POST'&&r.path==='/p/com.example.presentation/vms/:id/power'&&r.available);
  const refresh=()=>{resource.reload();routes.reload();};
  return <><Panel title="虚拟机" description={rows.length?'当前实例由 Echo Lab 提供，电源操作为模拟。':'查看此宿主机提供的虚拟机清单。'} actions={<Refresh pending={resource.pending||routes.pending} onClick={refresh}/>}>
    {resource.error!==undefined&&!unavailable&&<Problem error={resource.error} retry={resource.reload}/>}
    {resource.pending&&resource.data===undefined?<Loading/>:rows.length?<Table><TableHeader><TableRow><TableHead>虚拟机</TableHead><TableHead>状态</TableHead><TableHead>资源规格</TableHead><TableHead className="text-right">电源操作</TableHead><TableHead className="text-right">控制台</TableHead></TableRow></TableHeader><TableBody>{rows.map(vm=><TableRow key={vm.id}><TableCell><div className="stack-inline"><span className="entity-icon"><Monitor size={16}/></span><div><strong>{vm.name}</strong><div className="cell-note">{vm.os}</div></div></div></TableCell><TableCell><Status value={vm.state}/></TableCell><TableCell>{vm.vcpu} vCPU · {vm.memory_gib} GiB · {vm.disk_gib} GiB</TableCell><TableCell>{powerAvailable?<div className="actions justify-end">{(powerByState[vm.state]??[]).map(action=><Button key={action} size="sm" variant="outline" aria-label={`${powerActions[action]} ${vm.name}`} disabled={jobs.busy.has(`vm:${vm.id}`)} onClick={()=>setConfirm({vm,action})}>{powerActions[action]}</Button>)}</div>:<div className="cell-note text-right">{routes.pending?'检查可用性…':'电源操作未开放'}</div>}</TableCell><TableCell className="text-right"><Button asChild size="sm" variant="outline"><a href={vmHref(nodeID,vm.id)} aria-label={`管理 ${vm.name}`}><Monitor/>管理</a></Button></TableCell></TableRow>)}</TableBody></Table>:<Empty title={unavailable?'宿主机尚未提供虚拟机清单':'暂无虚拟机'} detail={unavailable?'可在宿主机的插件页启用 Echo 工作台，查看模拟实例。':undefined} action={unavailable&&<Button asChild variant="outline" size="sm"><a href={pluginsHref}>打开宿主机插件</a></Button>}/>}
  </Panel>{confirm&&<FormSheet title={`${powerActions[confirm.action]} ${confirm.vm.name}`} description="提交 Echo Lab 模拟电源操作。可在任务与审计查看结果。" confirm={powerActions[confirm.action]} destructive={['power_off','shutdown'].includes(confirm.action)} close={()=>setConfirm(undefined)} submit={async()=>{if(!powerAvailable)throw new Error('电源操作未开放。');await jobs.send(`vm:${confirm.vm.id}`,`${base}/vms/${segment(confirm.vm.id)}/power`,'POST',{action:confirm.action},powerActions[confirm.action],refresh);}}/>}</>;
}

export const nodeTabs=[{id:'vms',label:'虚拟机',icon:Monitor},{id:'plugins',label:'插件',icon:Blocks},{id:'routes',label:'路由',icon:Network},{id:'contracts',label:'契约',icon:FileCheck2},{id:'functions',label:'函数',icon:Braces},{id:'logs',label:'日志',icon:FileText}] as const;
