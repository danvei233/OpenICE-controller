import { useState } from 'react';
import { ArrowUpRight, CircleDot, FolderPlus, FolderTree, MoreHorizontal, Pencil, Plus, Server, Tag, Trash2, ChevronRight, ChevronDown } from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select';
import { Textarea } from '@/components/ui/textarea';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { agentPath, api, contains, formatTime, labelsFrom, segment, type Agent, type Group } from './api';
import { DateCell, Empty, Field, FormSheet, Loading, Notice, PageHeading, Panel, Problem, Refresh, SearchBox, Status, isIssue, isOnline } from './ui';

type NodeEdit = {agent?:Agent; group?:string} | {remove:Agent};
type GroupEdit = {group?:Group; parent?:string} | {remove:Group};
const childrenOf = (groups:Group[], parent='') => groups.filter(g=>(g.parent_id || '')===parent).sort((a,b)=>a.name.localeCompare(b.name,'zh-CN'));
function descendants(groups:Group[], id:string):Set<string> {
  const result = new Set<string>();
  function visit(parent:string) {
    if (result.has(parent)) return;
    result.add(parent);
    for (const child of childrenOf(groups,parent)) visit(child.id);
  }
  visit(id);return result;
}
export function groupName(groups:Group[], id?:string|null) {
  if (!id) return '未分组';
  const path:string[]=[];const seen=new Set<string>();
  while (id && !seen.has(id)) {
    seen.add(id);const found=groups.find(g=>g.id===id);
    if(!found) break;
    path.unshift(found.name);id=found.parent_id;
  }
  return path.join(' / ') || '未分组';
}
function orderedGroups(groups:Group[]) {
  const ordered:Group[] = [], seen = new Set<string>();
  const walk = (parent:string) => childrenOf(groups,parent).forEach(g=>{if(seen.has(g.id))return;seen.add(g.id);ordered.push(g);walk(g.id);});
  walk('');
  return [...ordered,...groups.filter(g=>!seen.has(g.id))];
}
export function GroupOptions({groups,excluded,placeholder='未分组'}:{groups:Group[];excluded?:Set<string>;placeholder?:string}) {
  return <><NativeSelectOption value="">{placeholder}</NativeSelectOption>{orderedGroups(groups).filter(g=>!excluded?.has(g.id)).map(g=><NativeSelectOption key={g.id} value={g.id}>{groupName(groups,g.id)}</NativeSelectOption>)}</>;
}
const readText=(data:FormData,key:string)=>String(data.get(key)??'').trim();

export function NodeEditor({edit,groups,close,saved}:{edit:NodeEdit;groups:Group[];close:()=>void;saved:(label:string)=>void}) {
  if ('remove' in edit) return <FormSheet title="移除节点" description={`${edit.remove.name} 将从 Controller 节点清单中移除。`} confirm="移除节点" close={close} destructive submit={async()=>{await api(agentPath(edit.remove.id),'DELETE');saved('已移除节点');}}/>;
  const a=edit.agent;
  return <FormSheet title={a?'编辑节点':'添加节点'} description={a?'修改此节点的连接信息、分组和标签。':'填写 Agent 地址与共享密钥，将节点接入工作台。'} confirm="保存节点" close={close} submit={async data=>{
    const payload={name:readText(data,'name'),endpoint:readText(data,'endpoint'),group_id:readText(data,'group_id'),tags:labelsFrom(readText(data,'tags'))};
    const secret=readText(data,'secret'), ca=readText(data,'ca_pem');
    if(!payload.name) throw new Error('请输入节点名称。');
    let url:URL;try{url=new URL(payload.endpoint);}catch{throw new Error('请输入完整的 Agent 地址。');}
    if (!['http:','https:'].includes(url.protocol)) throw new Error('Agent 地址需以 https:// 或 http:// 开头。');
    await api(a?agentPath(a.id):'agents',a?'PATCH':'POST',{...payload,...(secret?{secret}:{}),...(ca?{ca_pem:ca}:{})});
    saved(a?'节点已更新':'节点已添加');
  }}>
    <Field label="节点名称">{id=><Input id={id} name="name" required defaultValue={a?.name} placeholder="例如：北京生产节点"/>}</Field>
    <Field label="Agent 地址">{id=><Input id={id} name="endpoint" required type="url" defaultValue={a?.endpoint} placeholder="https://agent.example.com:18831"/>}</Field>
    <Field label="Agent 共享密钥" hint={a?'留空时保留当前密钥。':'输入当前 Agent 配置的共享密钥。'}>{id=><Input id={id} aria-describedby={`${id}-hint`} name="secret" type="password" required={!a} autoComplete="off"/>}</Field>
    <Field label="所属分组">{id=><NativeSelect id={id} name="group_id" defaultValue={a?.group_id ?? edit.group ?? ''} className="w-full"><GroupOptions groups={groups}/></NativeSelect>}</Field>
    <Field label="标签" hint="用逗号或顿号分隔多个标签。">{id=><Input id={id} aria-describedby={`${id}-hint`} name="tags" defaultValue={a?.tags?.join(', ')} placeholder="生产, Linux, 北京"/>}</Field>
    <details className="disclosure"><summary>证书设置</summary><Field label="CA 证书（PEM）" hint={a?'留空时保留当前证书。':'使用私有 CA 时，粘贴完整的 PEM 证书。'}>{id=><Textarea id={id} aria-describedby={`${id}-hint`} name="ca_pem" spellCheck={false} rows={4} placeholder="-----BEGIN CERTIFICATE-----"/>}</Field></details>
  </FormSheet>;
}

function GroupEditor({edit,groups,close,saved}:{edit:GroupEdit;groups:Group[];close:()=>void;saved:(label:string,id?:string)=>void}) {
  if ('remove' in edit) return <FormSheet title="删除分组" description={`确认删除分组「${edit.remove.name}」。移动组内节点和子分组后即可删除。`} confirm="删除分组" close={close} destructive submit={async()=>{await api(`groups/${segment(edit.remove.id)}`,'DELETE');saved('已删除分组',edit.remove.id);}}/>;
  const g=edit.group;
  return <FormSheet title={g?'编辑分组':'新建分组'} description={g?'更改分组名称或移动到另一父级。':'按地区、环境或业务建立分组。'} confirm="保存分组" close={close} submit={async data=>{
    const name=readText(data,'name');if(!name)throw new Error('请输入分组名称。');
    await api(g?`groups/${segment(g.id)}`:'groups',g?'PATCH':'POST',{name,parent_id:readText(data,'parent_id')});saved(g?'分组已更新':'分组已创建');
  }}>
    <Field label="分组名称">{id=><Input id={id} name="name" required defaultValue={g?.name} placeholder="例如：生产环境"/>}</Field>
    <Field label="父级分组">{id=><NativeSelect id={id} name="parent_id" defaultValue={g?.parent_id ?? edit.parent ?? ''} className="w-full"><GroupOptions groups={groups} excluded={g?descendants(groups,g.id):undefined} placeholder="顶层分组"/></NativeSelect>}</Field>
  </FormSheet>;
}

export type Fleet = {agents:Agent[]; groups:Group[]; pending:boolean; error?:unknown; groupError?:unknown; reload:()=>void};
const all=':all', ungrouped=':ungrouped';

export function Inventory({agents,groups,pending,error,groupError,reload}:Fleet) {
  const [selected,setSelected]=useState(all),[collapsed,setCollapsed]=useState<Set<string>>(new Set()),[groupQuery,setGroupQuery]=useState('');
  const [query,setQuery]=useState(''),[status,setStatus]=useState('all'),[tag,setTag]=useState('');
  const [edit,setEdit]=useState<NodeEdit>(),[manage,setManage]=useState<GroupEdit>(),[notice,setNotice]=useState('');
  const group = groups.find(g=>g.id===selected);
  const included = group && descendants(groups,group.id);
  const inside=agents.filter(a=>included ? !!a.group_id && included.has(a.group_id) : selected===ungrouped ? !a.group_id : true);
  const tags=[...new Set(agents.flatMap(a=>a.tags ?? []))].sort((a,b)=>a.localeCompare(b,'zh-CN'));
  const filtered=!!query||status!=='all'||!!tag;
  const visible=inside.filter(a=>(status==='all'||(status==='online' ? isOnline(a.status) : status==='issue' ? isIssue(a.status) : !isOnline(a.status)&&!isIssue(a.status))) && (!tag||a.tags?.includes(tag)) && contains(query,a.name,a.endpoint,a.platform,a.version,...(a.tags??[])));
  const queryGroups = groupQuery.trim() ? new Set(groups.filter(g=>contains(groupQuery,groupName(groups,g.id))).map(g=>g.id)) : undefined;
  const nodeSaved=(label:string)=>{setNotice(label);reload();};
  function groupTree(parent:string, depth=0, ancestry=new Set<string>()) {
    return childrenOf(groups,parent).filter(g=>!ancestry.has(g.id)).map(g=>{
      const branch=descendants(groups,g.id);
      if(queryGroups && ![...branch].some(id=>queryGroups.has(id)))return null;
      const hasChildren=childrenOf(groups,g.id).length>0, open=!!queryGroups||!collapsed.has(g.id);
      const count=agents.filter(a=>a.group_id && branch.has(a.group_id)).length;
      return <li key={g.id}><div className={`group-row ${selected===g.id?'selected':''}`} style={{paddingInlineStart:`${depth*13+3}px`}}>
        {hasChildren?<button className="group-fold" aria-expanded={open} aria-label={`${open?'收起':'展开'} ${g.name}`} onClick={()=>setCollapsed(old=>{const next=new Set(old);next.has(g.id)?next.delete(g.id):next.add(g.id);return next;})}>{open?<ChevronDown/>:<ChevronRight/>}</button>:<span className="group-fold"/>}
        <button className="group-select" aria-pressed={selected===g.id} onClick={()=>setSelected(g.id)}><span>{g.name}</span><small>{count}</small></button>
        <Button size="icon-sm" variant="ghost" className="group-options" aria-label={`编辑分组 ${g.name}`} title={`编辑分组 ${g.name}`} onClick={()=>setManage({group:g})}><MoreHorizontal/></Button>
      </div>{hasChildren&&open&&<ul>{groupTree(g.id,depth+1,new Set([...ancestry,g.id]))}</ul>}</li>;
    });
  }
  const sliceTitle=group?.name ?? (selected===ungrouped ? '未分组' : '所有节点');
  return <>
    <PageHeading title="宿主机" description="按分组和标签管理接入的 Agent，查看连接状态和虚拟机。" actions={<><Refresh pending={pending} onClick={reload}/><Button onClick={()=>setEdit({group:group?.id})}><Plus/>添加宿主机</Button></>}/>
    {notice && <Notice>{notice}</Notice>}
    <div className="inventory-grid">
      <Panel title="节点分组" actions={<Button variant="ghost" size="icon-sm" title="新建分组" aria-label="新建分组" onClick={()=>setManage({parent:group?.id})}><FolderPlus/></Button>} className="groups-panel">
        <div className="group-tools"><SearchBox label="查找分组" value={groupQuery} onChange={setGroupQuery}/></div>
        {groupError!==undefined && <Problem error={groupError} retry={reload}/>}
        <div className="group-tree"><button className={`root-group ${selected===all?'selected':''}`} aria-pressed={selected===all} onClick={()=>setSelected(all)}><Server/><span>所有节点</span><small>{agents.length}</small></button>
          <button className={`root-group ${selected===ungrouped?'selected':''}`} aria-pressed={selected===ungrouped} onClick={()=>setSelected(ungrouped)}><CircleDot/><span>未分组</span><small>{agents.filter(a=>!a.group_id).length}</small></button>
          <div className="tree-divider"/><ul>{groupTree('')}</ul>
          {!groups.length&&<p className="group-indicator">{pending?'正在读取分组…':'暂无自定义分组'}</p>}
          {queryGroups?.size===0&&<p className="group-indicator">没有匹配的分组</p>}
        </div>
      </Panel>
      <Panel title={sliceTitle} description={`显示 ${visible.length} / ${inside.length} 台节点`} actions={group&&<><Button size="sm" variant="outline" onClick={()=>setManage({group})}><Pencil/>编辑分组</Button><Button size="icon-sm" variant="ghost" title="删除分组" aria-label="删除分组" onClick={()=>setManage({remove:group})}><Trash2/></Button></>}>
        <div className="filters"><SearchBox label="搜索节点或地址" value={query} onChange={setQuery}/><NativeSelect aria-label="筛选连接状态" value={status} onChange={e=>setStatus(e.target.value)}><option value="all">全部状态</option><option value="online">在线</option><option value="issue">连接异常</option><option value="unknown">待检查</option></NativeSelect><NativeSelect aria-label="筛选标签" value={tag} onChange={e=>setTag(e.target.value)}><option value="">全部标签</option>{tags.map(t=><option key={t}>{t}</option>)}</NativeSelect></div>
        {error!==undefined && <Problem error={error} retry={reload}/>}
        {pending&&!agents.length ? <Loading/> : visible.length ? <Table className="inventory-table">
          <TableHeader><TableRow>
            <TableHead>节点</TableHead><TableHead>连接状态</TableHead><TableHead className="desktop-column">分组与标签</TableHead>
            <TableHead className="desktop-column">最近连接</TableHead><TableHead className="text-right">操作</TableHead>
          </TableRow></TableHeader>
          <TableBody>{visible.map(a=><TableRow key={a.id}>
            <TableCell><div className="entity stack-inline">
              <span className="entity-icon"><Server size={16}/></span>
              <div>
                <a className="entity-title" href={`#/nodes/${segment(a.id)}`}>{a.name}<ArrowUpRight aria-hidden size={12}/></a>
                <div className="cell-note code endpoint-note" title={a.endpoint}>{a.endpoint}</div>
                <div className="mobile-node-meta cell-note">{groupName(groups,a.group_id)}{a.tags?.length?` · ${a.tags.join(' · ')}`:''}</div>
              </div>
            </div></TableCell>
            <TableCell><Status value={a.status}/></TableCell>
            <TableCell className="desktop-column">
              <div className="cell-note group-label"><FolderTree size={13}/>{groupName(groups,a.group_id)}</div>
              <div className="tags">{(a.tags??[]).map(t=><Badge variant="secondary" key={t}><Tag size={11}/>{t}</Badge>)}</div>
            </TableCell>
            <TableCell className="desktop-column time"><DateCell raw={a.last_seen} text={formatTime(a.last_seen)}/></TableCell>
            <TableCell><div className="actions justify-end">
              <Button variant="ghost" size="icon-sm" title={`编辑 ${a.name}`} aria-label={`编辑 ${a.name}`} onClick={()=>setEdit({agent:a})}><Pencil/></Button>
              <Button variant="ghost" size="icon-sm" title={`移除 ${a.name}`} aria-label={`移除 ${a.name}`} onClick={()=>setEdit({remove:a})}><Trash2/></Button>
            </div></TableCell>
          </TableRow>)}</TableBody>
        </Table> : <Empty title={filtered?'无匹配节点':'此分组暂无节点'} detail={filtered?'可调整搜索词和筛选条件。':'添加新节点，或在节点编辑中调整分组。'} action={!agents.length&&!error&&<Button variant="outline" size="sm" onClick={()=>setEdit({group:group?.id})}><Plus/>添加第一个节点</Button>}/>}
      </Panel>
    </div>
    {edit&&<NodeEditor edit={edit} groups={groups} close={()=>setEdit(undefined)} saved={nodeSaved}/>}
    {manage&&<GroupEditor edit={manage} groups={groups} close={()=>setManage(undefined)} saved={(label,id)=>{if(id===selected)setSelected(all);nodeSaved(label);}}/>}
  </>;
}
