import { useEffect, useState, type FormEvent, type ReactNode } from 'react';
import { createRoot } from 'react-dom/client';
import { Activity, ArrowLeft, ArrowRight, Blocks, ChevronRight, Eye, EyeOff, Fingerprint, FolderTree, LayoutGrid, Link2, LoaderCircle, LogOut, Monitor, Moon, RefreshCw, Server, Sun } from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Sidebar, SidebarContent, SidebarFooter, SidebarGroup, SidebarGroupLabel, SidebarHeader, SidebarInset, SidebarMenu, SidebarMenuButton, SidebarMenuItem, SidebarProvider, SidebarTrigger, useSidebar } from '@/components/ui/sidebar';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { APIError, agentPath, api, formatTime, segment, useResource, type Agent, type Group } from './api';
import { ActivityPage, Overview } from './activity';
import { Contracts, Functions, JobNotice, Logs, Machines, Plugins, Routes, nodeTabs, useJobs } from './catalogs';
import { groupName, Inventory, NodeEditor, type Fleet } from './inventory';
import { DateCell, Empty, Field, Loading, Notice, PageHeading, Problem, Status, isOnline } from './ui';
import './style.css';

type Page='overview'|'nodes'|'activity'|'plugins';
type Route={page:Page;id?:string;tab?:string;params:URLSearchParams};
const navigation=[{id:'overview',label:'运行总览',icon:LayoutGrid},{id:'nodes',label:'宿主机',icon:Server},{id:'activity',label:'任务与审计',icon:Activity},{id:'plugins',label:'主控插件',icon:Blocks}] as const;
function readRoute():Route {
  const [url,query]=location.hash.replace(/^#\/?/,'').split('?'),[page,id,tab]=url.split('/');
  try {return {page:navigation.some(n=>n.id===page)?page as Page:'overview',id:id?decodeURIComponent(id):undefined,tab,params:new URLSearchParams(query)};}
  catch {return {page:'overview',params:new URLSearchParams()};}
}
function useRoute() {
  const [route,setRoute]=useState(readRoute);
  useEffect(()=>{const update=()=>setRoute(readRoute());window.addEventListener('hashchange',update);return()=>window.removeEventListener('hashchange',update);},[]);
  return route;
}

function Brand() {
  return <span className="brand"><span className="brand-mark"><img src="/ice.svg" width="26" height="26" alt=""/></span><span><strong>OPENICE</strong><small>CONTROLLER</small></span></span>;
}
function ThemeControl({dark,onClick}:{dark:boolean;onClick:()=>void}) {
  return <Button variant="ghost" size="icon" aria-label={dark?'启用浅色主题':'启用深色主题'} title={dark?'启用浅色主题':'启用深色主题'} onClick={onClick}>{dark?<Sun/>:<Moon/>}</Button>;
}
function Login({error,expired,onLogin,dark,toggleTheme}:{error?:unknown;expired:boolean;onLogin:()=>void;dark:boolean;toggleTheme:()=>void}) {
  const [issue,setIssue]=useState(error), [busy,setBusy]=useState(false);
  const [visible,setVisible]=useState(false);
  async function login(e:FormEvent<HTMLFormElement>) {
    e.preventDefault();if(busy)return;
    const fields=new FormData(e.currentTarget);
    const username=String(fields.get('username')??'').trim();
    const password=String(fields.get('password')??'');
    if(!username||!password){setIssue('请输入账号和密码。');return;}
    setIssue(undefined);setBusy(true);
    try{await api('session','POST',{username,password});onLogin();}catch(issue){setIssue(issue);}finally{setBusy(false);}
  }
  return <main className="signin">
    <header><Brand/><ThemeControl dark={dark} onClick={toggleTheme}/></header>
    <div className="signin-layout">
      <div className="signin-intro">
        <span className="eyebrow">OPENICE · VIRTUALIZATION</span>
        <h1>虚拟化管理平台</h1>
        <p>集中管理宿主机和虚拟机，跟踪连接状态与运维任务。</p>
        <ul className="signin-capabilities">
          <li><Server aria-hidden/><div><strong>宿主机</strong><small>按机房、分组和标签组织 Agent</small></div></li>
          <li><Monitor aria-hidden/><div><strong>虚拟机</strong><small>在宿主机内查看实例和电源操作</small></div></li>
          <li><Activity aria-hidden/><div><strong>任务与审计</strong><small>查看操作进度、结果和历史记录</small></div></li>
        </ul>
      </div>
      <section className="signin-card" aria-labelledby="signin-title">
        <span className="entity-icon"><Fingerprint size={21}/></span>
        <h2 id="signin-title">登录管理平台</h2>
        <p>使用管理员账号继续。</p>
        {expired&&!issue&&<Problem error="会话已到期，请重新登录。"/>}
        {issue!==undefined&&<Problem error={issue}/>}
        <form onSubmit={login}>
          <Field label="账号">{id=><Input required id={id} name="username" autoComplete="username" spellCheck={false} autoCapitalize="none" maxLength={64} placeholder="输入账号"/>}</Field>
          <Field label="密码">{id=><span className="password-field"><Input required id={id} name="password" type={visible?'text':'password'} autoComplete="current-password" spellCheck={false} maxLength={256} placeholder="输入密码"/><Button type="button" variant="ghost" size="icon-sm" aria-label={visible?'隐藏密码':'显示密码'} onClick={()=>setVisible(value=>!value)}>{visible?<EyeOff/>:<Eye/>}</Button></span>}</Field>
          <Button disabled={busy} type="submit" className="w-full">{busy?<><LoaderCircle className="animate-spin"/>正在登录</>:<>登录<ArrowRight/></>}</Button>
        </form>
      </section>
    </div>
    <footer>OPENICE Controller <span>虚拟化管理平台</span></footer>
  </main>;
}
function Rail({page}:{page:Page}) {
  const {setOpenMobile}=useSidebar();
  const sections=[{title:'资源管理',items:navigation.slice(0,2)},{title:'平台运维',items:navigation.slice(2)}];
  return <Sidebar collapsible="offcanvas"><SidebarHeader className="rail-header"><a href="#/overview" aria-label="OPENICE 运行总览" onClick={()=>setOpenMobile(false)}><Brand/></a></SidebarHeader><SidebarContent className="rail-content">{sections.map(({title,items})=><SidebarGroup key={title}><SidebarGroupLabel>{title}</SidebarGroupLabel><nav aria-label={title}><SidebarMenu>{items.map(({id,label,icon:Icon})=><SidebarMenuItem key={id}><SidebarMenuButton asChild isActive={page===id}><a href={`#/${id}`} aria-current={page===id?'page':undefined} onClick={()=>setOpenMobile(false)}><Icon/><span>{label}</span></a></SidebarMenuButton></SidebarMenuItem>)}</SidebarMenu></nav></SidebarGroup>)}</SidebarContent><SidebarFooter className="rail-footer"><div><span className="rail-dot" aria-hidden/><strong>Controller</strong><small>虚拟化管理</small></div></SidebarFooter></Sidebar>;
}
function Detail({agent,groups,reload,tab}:{agent:Agent;groups:Group[];reload:()=>void;tab?:string}) {
  const [edit,setEdit]=useState(false),[checking,setChecking]=useState(''),[notice,setNotice]=useState(''),[error,setError]=useState<unknown>();
  const jobs=useJobs();
  const base=agentPath(agent.id), current=nodeTabs.some(t=>t.id===tab)?tab!:'vms';
  async function check(kind:'test'|'sync') {
    if(checking)return;
    setChecking(kind);setError(undefined);setNotice('');
    try {const updated=await api<Agent>(`${base}/${kind}`,'POST',{});reload();if(updated?.error&&!isOnline(updated.status))setError(updated.error);else setNotice(kind==='test'?'连接检查已完成':'节点状态已同步');}
    catch(error){setError(error);reload();}finally{setChecking('');}
  }
  return <>
    <a href="#/nodes" className="back-link"><ArrowLeft size={15}/>返回宿主机</a>
    <PageHeading title={agent.name} description={agent.endpoint} actions={<><Button variant="outline" onClick={()=>setEdit(true)}>编辑节点</Button><Button variant="outline" disabled={!!checking} onClick={()=>void check('test')}><Link2/> {checking==='test'?'正在测试…':'测试连接'}</Button><Button disabled={!!checking} onClick={()=>void check('sync')}><RefreshCw className={checking==='sync'?'animate-spin':''}/>同步节点</Button></>}/>
    <div className="node-summary"><div><small>连接状态</small><Status value={agent.status}/></div><div><small>所属分组</small><span className="stack-inline"><FolderTree size={15}/>{groupName(groups,agent.group_id)}</span></div><div><small>Agent 版本 / 平台</small><span className="code">{agent.version||'—'} / {agent.platform||'—'}</span></div><div><small>最近连接</small><span><DateCell raw={agent.last_seen} text={formatTime(agent.last_seen)}/></span></div>{!!agent.tags?.length&&<div><small>标签</small><span className="tags">{agent.tags.map(t=><Badge key={t} variant="secondary">{t}</Badge>)}</span></div>}</div>
    {(error!==undefined||agent.error)&&<Problem error={error??agent.error}/>}
    {notice&&<Notice>{notice}</Notice>}
    <JobNotice jobs={jobs}/>
    <Tabs value={current} onValueChange={v=>{location.hash=`/nodes/${segment(agent.id)}/${v}`;}}><div className="tab-scroll"><TabsList aria-label="节点详情">{nodeTabs.map(({id,label,icon:Icon})=><TabsTrigger key={id} value={id}><Icon/>{label}</TabsTrigger>)}</TabsList></div>
      <TabsContent value="vms"><Machines base={base} jobs={jobs} pluginsHref={`#/nodes/${segment(agent.id)}/plugins`}/></TabsContent><TabsContent value="plugins"><Plugins base={base} jobs={jobs}/></TabsContent><TabsContent value="routes"><Routes base={base} jobs={jobs}/></TabsContent><TabsContent value="contracts"><Contracts base={base}/></TabsContent><TabsContent value="functions"><Functions base={base}/></TabsContent><TabsContent value="logs"><Logs base={base}/></TabsContent>
    </Tabs>
    {edit&&<NodeEditor edit={{agent}} groups={groups} close={()=>setEdit(false)} saved={label=>{setNotice(label);reload();}}/>}
  </>;
}
function LocalPlugins() {
  const jobs=useJobs();
  return <><PageHeading title="主控插件" description="管理虚拟化平台自身的扩展、配置和运行状态。"/><JobNotice jobs={jobs}/><Plugins jobs={jobs}/></>;
}
function Workspace({dark,toggleTheme,logout}:{dark:boolean;toggleTheme:()=>void;logout:()=>Promise<void>}) {
  const route=useRoute();
  const agents=useResource<Agent[]>('agents',12000),groups=useResource<Group[]>('groups',20000);
  const [loggingOut,setLoggingOut]=useState(false),[issue,setIssue]=useState<unknown>();
  const fleet:Fleet={agents:agents.data??[],groups:groups.data??[],pending:agents.pending||groups.pending,error:agents.error,groupError:groups.error,reload:()=>{agents.reload();groups.reload();}};
  const current=navigation.find(n=>n.id===route.page)!;
  const selected=route.id&&route.page==='nodes'?fleet.agents.find(a=>a.id===route.id):undefined;
  let content:ReactNode;
  if(route.page==='nodes'&&route.id) content=selected?<Detail key={selected.id} agent={selected} groups={fleet.groups} reload={fleet.reload} tab={route.tab}/>:agents.pending?<Loading/>:agents.error!==undefined?<Problem error={agents.error} retry={fleet.reload}/>:<Empty title="找不到此宿主机" detail="可在宿主机清单中查看当前接入的 Agent。" action={<Button asChild variant="outline"><a href="#/nodes">返回宿主机</a></Button>}/>;
  if(route.page==='nodes'&&!route.id) content=<Inventory {...fleet}/>;
  if(route.page==='overview') content=<Overview {...fleet}/>;
  if(route.page==='activity') content=<ActivityPage agents={fleet.agents} tab={route.id==='audit'?'audit':'tasks'} selected={route.params.get('task')}/>;
  if(route.page==='plugins') content=<LocalPlugins/>;
  async function leave() {
    if(loggingOut)return;
    setLoggingOut(true);setIssue(undefined);
    try{await logout();}catch(issue){setIssue(issue);}finally{setLoggingOut(false);}
  }
  return <SidebarProvider className="shell" style={{'--sidebar-width':'14rem'} as React.CSSProperties}><a className="skip-link" href="#main-content" onClick={e=>{e.preventDefault();document.getElementById('main-content')?.focus();}}>跳到主要内容</a><Rail page={route.page}/><SidebarInset className="main-inset"><header className="topbar"><div className="breadcrumbs"><SidebarTrigger aria-label="切换侧边导航"/><span className="crumb-divider" aria-hidden/><span>工作空间</span><ChevronRight aria-hidden size={13}/><strong>{current.label}</strong>{selected&&<><ChevronRight aria-hidden size={13}/><strong className="crumb-detail">{selected.name}</strong></>}</div><div className="top-actions"><ThemeControl dark={dark} onClick={toggleTheme}/><Button variant="ghost" size="sm" aria-label="退出登录" onClick={()=>void leave()} disabled={loggingOut}><LogOut/><span className="logout-label">退出</span></Button></div></header><div className="content" id="main-content" tabIndex={-1}>{issue!==undefined&&<Problem error={issue}/>} {content}</div></SidebarInset></SidebarProvider>;
}
function initialTheme() {
  const saved=localStorage.getItem('openice.controller.theme');
  return saved==='dark'||(saved!=='light'&&matchMedia('(prefers-color-scheme: dark)').matches);
}
function App() {
  const [dark,setDark]=useState(initialTheme),[session,setSession]=useState<'loading'|'signed-out'|'signed-in'>('loading'),[error,setError]=useState<unknown>(),[expired,setExpired]=useState(false);
  useEffect(()=>{document.documentElement.classList.toggle('dark',dark);document.documentElement.style.colorScheme=dark?'dark':'light';},[dark]);
  useEffect(()=>{
    const request=new AbortController();
    api<{authenticated:boolean}>('session','GET',undefined,request.signal).then(value=>{setSession(value?.authenticated?'signed-in':'signed-out');}).catch(issue=>{if(request.signal.aborted)return;if(!(issue instanceof APIError&&issue.status===401))setError(issue);setSession('signed-out');});
    const onExpiry=()=>{setExpired(true);setSession('signed-out');};
    window.addEventListener('openice-session-expired',onExpiry);
    return ()=>{request.abort();window.removeEventListener('openice-session-expired',onExpiry);};
  },[]);
  const toggleTheme=()=>setDark(value=>{localStorage.setItem('openice.controller.theme',value?'light':'dark');return !value;});
  if(session==='loading')return <main className="session-load"><Brand/><span role="status"><LoaderCircle size={17} className="animate-spin"/>正在验证会话…</span></main>;
  if(session==='signed-out')return <Login dark={dark} toggleTheme={toggleTheme} expired={expired} error={error} onLogin={()=>{setExpired(false);setError(undefined);setSession('signed-in');}}/>;
  return <Workspace dark={dark} toggleTheme={toggleTheme} logout={async()=>{await api('session','DELETE');setExpired(false);location.hash='/overview';setSession('signed-out');}}/>;
}

createRoot(document.getElementById('root')!).render(<App/>);
