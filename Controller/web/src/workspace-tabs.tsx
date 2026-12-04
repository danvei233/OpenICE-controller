// Page tracking and adjacent-tab navigation adapted from Ell Admin (MIT).
// See public/licenses/ell-admin.txt for attribution.
import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { Activity as ActivityIcon, Blocks, ChevronDown, LayoutGrid, Monitor, Server, X } from 'lucide-react';
import { DropdownMenu } from 'radix-ui';
import { Button } from '@/components/ui/button';
import { segment } from './api';

export const navigation=[{id:'overview',label:'运行总览',icon:LayoutGrid},{id:'nodes',label:'宿主机',icon:Server},{id:'activity',label:'任务与审计',icon:ActivityIcon},{id:'plugins',label:'主控插件',icon:Blocks}] as const;
export const nodePages=['vms','plugins','routes','contracts','functions','logs'] as const;
export type Route={page:(typeof navigation)[number]['id'];id?:string;tab?:string;vm?:string;params:URLSearchParams;href:string;key:string};
const home='#/overview';
const storageKey='openice.controller.workspace';
export const vmHref=(node:string,vm:string)=>`#/nodes/${segment(node)}/vms/${segment(vm)}`;

function readRoute(hash=location.hash):Route {
  const [path,query]=hash.replace(/^#\/?/,'').split(/\?(.*)/s,2);
  const [page,id,tab,vm]=path.split('/');
  const params=new URLSearchParams(query);
  try {
    if(page==='nodes'&&id){
      const node=decodeURIComponent(id), sub=nodePages.find(entry=>entry===tab)??'vms';
      const machine=sub==='vms'&&vm?decodeURIComponent(vm):undefined;
      const href=machine?vmHref(node,machine):`#/nodes/${segment(node)}/${sub}`;
      return {page,id:node,tab:sub,vm:machine,params,href,key:href};
    }
    if(page==='activity'){
      const key=id==='audit'?'#/activity/audit':'#/activity/tasks';
      const task=id!=='audit'?params.get('task'):null;
      return {page,id:id==='audit'?'audit':'tasks',params,href:task?`${key}?task=${segment(task)}`:key,key};
    }
    if(page==='nodes'||page==='plugins')return {page,params,href:`#/${page}`,key:`#/${page}`};
  } catch { /* Invalid percent escapes return to the overview. */ }
  return {page:'overview',params:new URLSearchParams(),href:home,key:home};
}

function withRoute(pages:Route[],route:Route) {
  const index=pages.findIndex(item=>item.key===route.key);
  if(index>=0)return pages.map((item,i)=>i===index?route:item);
  return [...pages,route];
}
function initialPages() {
  let pages=[readRoute(home)];
  try {
    const saved:unknown=JSON.parse(sessionStorage.getItem(storageKey)??'[]');
    if(Array.isArray(saved))for(const href of saved)if(typeof href==='string'&&href.startsWith('#/'))pages=withRoute(pages,readRoute(href));
  }catch { /* Workspace storage is optional. */ }
  return withRoute(pages,readRoute());
}
export function clearWorkspace() {
  try { sessionStorage.removeItem(storageKey); } catch { /* Browser storage may be disabled. */ }
}
export function useWorkspacePages() {
  const [workspace,setWorkspace]=useState(()=>({route:readRoute(),pages:initialPages()}));
  useEffect(()=>{
    const sync=()=>{const route=readRoute();setWorkspace(old=>({route,pages:withRoute(old.pages,route)}));};
    window.addEventListener('hashchange',sync);
    return()=>window.removeEventListener('hashchange',sync);
  },[]);
  useEffect(()=>{
    try { sessionStorage.setItem(storageKey,JSON.stringify(workspace.pages.map(page=>page.href))); } catch { /* Browser storage may be disabled. */ }
  },[workspace.pages]);
  function close(key:string) {
    const index=workspace.pages.findIndex(page=>page.key===key);
    if(index<1)return;
    const pages=workspace.pages.filter(page=>page.key!==key);
    const route=workspace.route.key===key?pages[index]??pages[index-1]:workspace.route;
    setWorkspace({route,pages});
    if(route.key!==workspace.route.key)location.replace(route.href);
  }
  function keep(keepActive:boolean) {
    const pages=workspace.pages.filter(page=>page.key===home||(keepActive&&page.key===workspace.route.key));
    const route=keepActive?workspace.route:pages[0];
    setWorkspace({route,pages});
    if(route.key!==workspace.route.key)location.replace(route.href);
  }
  return {...workspace,close,keep};
}

export function WorkspaceTabs({pages,route,close,keep,label}:{pages:Route[];route:Route;close:(key:string)=>void;keep:(keepActive:boolean)=>void;label:(page:Route)=>string}) {
  const activeLink=useRef<HTMLAnchorElement>(null),restoreFocus=useRef(false);
  useLayoutEffect(()=>{
    activeLink.current?.scrollIntoView({block:'nearest',inline:'nearest'});
    if(restoreFocus.current){activeLink.current?.focus({preventScroll:true});restoreFocus.current=false;}
  },[route.key]);
  return <div className="workspace-tabs">
    <nav className="workspace-tab-scroll" aria-label="工作区页签">{pages.map(page=>{
      const active=page.key===route.key,name=label(page), Icon=page.vm?Monitor:navigation.find(item=>item.id===page.page)!.icon;
      return <div className="workspace-tab" data-active={active} key={page.key}>
        <a ref={active?activeLink:null} href={page.href} aria-current={active?'page':undefined} title={name}><Icon size={15} aria-hidden/><span>{name}</span></a>
        {page.key!==home&&<button type="button" className="workspace-tab-close" aria-label={`关闭 ${name}`} title={`关闭 ${name}`} onClick={()=>{restoreFocus.current=active;if(!active)activeLink.current?.focus({preventScroll:true});close(page.key);}}><X size={14}/></button>}
      </div>;
    })}</nav>
    <DropdownMenu.Root><DropdownMenu.Trigger asChild><Button size="icon-sm" variant="ghost" aria-label="管理工作区页签"><ChevronDown/></Button></DropdownMenu.Trigger><DropdownMenu.Portal><DropdownMenu.Content align="end" sideOffset={6} className="workspace-tab-menu"><DropdownMenu.Item disabled={pages.length<2||pages.length===2&&route.key!==home} onSelect={()=>keep(true)}>关闭其他页签</DropdownMenu.Item><DropdownMenu.Item disabled={pages.length<2} onSelect={()=>keep(false)}>关闭全部页签</DropdownMenu.Item></DropdownMenu.Content></DropdownMenu.Portal></DropdownMenu.Root>
  </div>;
}
