import { expect, test, type Page } from '@playwright/test';

const time = '2026-12-04T11:00:00Z';

async function fixture(page: Page, signedIn = true) {
  let authenticated = signedIn;
  let node = { id:'edge', name:'北区节点', endpoint:'https://node.local', group_id:'east', tags:['演示','Linux'], status:'online', version:'0.1', platform:'linux/amd64', last_seen:time };
  let groups = [{id:'region',name:'总部',parent_id:''},{id:'east',name:'北区',parent_id:'region'}];
  let tasks: Array<Record<string, string>> = []; let taskReads = 0;
  const requests: Array<{path:string; method:string; data:any}> = [];
  await page.route('**/api/v1/**', async route => {
    const request = route.request();
    const path = new URL(request.url()).pathname.slice(8);
    const method = request.method();
    const data = request.postDataJSON();
    requests.push({path,method,data});
    const json = (value: unknown, status = 200) => route.fulfill({status,json:value});
    if (path === 'session') {
      if (method === 'POST' && data.username === 'admin' && data.password === 'change-me') authenticated = true;
      if (method === 'DELETE') authenticated = false;
      if (method === 'DELETE' || (method === 'POST' && authenticated)) return route.fulfill({status:204});
      if (method === 'POST') return json({error:{message:'账号或密码错误',code:'UNAUTHENTICATED'}},401);
      return authenticated ? json({authenticated:true}) : json({error:{message:'需要登录',code:'unauthorized'}},401);
    }
    if (path === 'agents') return json([node]);
    if (path === 'agents/edge' && method === 'PATCH') { node = {...node,...data}; return json(node); }
    if (path === 'groups' && method === 'POST') { const group = {...data,id:'new'}; groups.push(group); return json(group,201); }
    if (path === 'groups') return json(groups);
    if (path === 'groups/region' && method === 'DELETE') return json({error:{message:'请先移动此分组的子分组',code:'CONFLICT'}},409);
    if (path === 'tasks') return json(tasks.filter(task=>task.id!=='task-route'));
    if (path.startsWith('tasks/')) {
      const id = path.slice(6);
      if (id === 'task-route' && ++taskReads > 1) tasks = tasks.map(task => task.id === id ? {...task,status:'succeeded'} : task);
      const task = tasks.find(task=>task.id===id);
      return task ? json(task) : json({error:{message:'任务未找到'}},404);
    }
    if (path === 'audit') return json([]);
    if (path === 'agents/edge/plugins') return json([{package:'demo.echo',name:'Echo Lab',status:'running',enabled:true,version:'1.0.0',routes:[{method:'GET',path:'/vms',enabled:true}]}]);
    if (path === 'agents/edge/routes') return json([{package:'demo.echo',method:'GET',path:'/p/demo.echo/vms',enabled:true,available:true}]);
    if (path === 'agents/edge/plugins/demo.echo/config' && method === 'GET') return json({listen:true});
    if (path.startsWith('agents/edge/plugins/demo.echo/') && method === 'PUT') {
      const kind = path.split('/').at(-1)!;
      const task = { id:`task-${kind}`, agent_id:'edge', status:kind === 'route' ? 'queued' : 'succeeded', kind:`plugin.${kind}`, created_at:time, updated_at:time };
      tasks = [task,...tasks]; return json(task,202);
    }
    return json({error:{message:'接口未找到',code:'not_found'}},404);
  });
  return requests;
}

test('登录后按分组查看节点，并修改分组和自由标签', async ({page}) => {
  const requests = await fixture(page, false);
  await page.goto('/');
  await expect(page.getByRole('heading',{name:'虚拟化管理平台'})).toBeVisible();
  await page.getByLabel('账号',{exact:true}).fill('admin');
  const password=page.getByLabel('密码',{exact:true});
  await password.fill('incorrect');
  await page.getByRole('button',{name:'登录'}).click();
  await expect(page.getByRole('alert')).toHaveText('账号或密码错误');
  await password.fill('change-me');
  await page.getByRole('button',{name:'显示密码'}).click();
  await expect(password).toHaveAttribute('type','text');
  await page.getByRole('button',{name:'隐藏密码'}).click();
  await expect(password).toHaveAttribute('type','password');
  await page.getByRole('button',{name:'登录'}).click();
  await expect(page.getByRole('heading',{name:'运行总览'})).toBeVisible();
  await page.getByRole('link',{name:'宿主机',exact:true}).click();
  await page.getByRole('button',{name:'收起 总部'}).click();
  await expect(page.getByRole('button',{name:'北区 1',exact:true})).toHaveCount(0);
  await page.getByRole('button',{name:'展开 总部'}).click();
  await page.getByRole('button',{name:'北区 1',exact:true}).click();
  await expect(page.getByRole('link',{name:'北区节点'})).toBeVisible();
  await page.getByRole('button',{name:'新建分组'}).click();
  await page.getByLabel('分组名称').fill('测试区');
  await page.getByRole('button',{name:'保存分组'}).click();
  await expect.poll(() => requests.find(r => r.path === 'groups' && r.method === 'POST')?.data.name).toBe('测试区');
  await page.getByRole('button',{name:'编辑 北区节点'}).click();
  await page.getByLabel('所属分组').selectOption('new');
  await page.getByLabel('标签',{exact:true}).fill('预览、 Linux, 预览');
  await page.getByRole('button',{name:'保存节点'}).click();
  await expect.poll(() => requests.find(r => r.path === 'agents/edge' && r.method === 'PATCH')?.data).toEqual({name:'北区节点',endpoint:'https://node.local',group_id:'new',tags:['预览','Linux']});
});

test('提交路由原始路径和 JSON 配置，任务视图能看到结果', async ({page}) => {
  const requests = await fixture(page);
  await page.goto('/#/nodes/edge/routes');
  await expect(page.getByRole('heading',{name:'北区节点'})).toBeVisible();
  const routeSwitch = page.getByRole('switch',{name:'GET /p/demo.echo/vms'});
  await routeSwitch.click();
  await expect(routeSwitch).toBeDisabled();
  await expect(routeSwitch).toBeEnabled();
  await expect.poll(() => requests.find(r => r.path.endsWith('/route') && r.method === 'PUT')?.data).toEqual({method:'GET',path:'/vms',enabled:false});
  await page.getByRole('link',{name:'查看任务'}).click();
  await expect(page.getByText('task-route')).toBeVisible();
  await page.getByRole('link',{name:'显示所有任务'}).click();
  await expect(page.getByText('task-route')).toHaveCount(0);
  await page.goto('/#/nodes/edge/plugins');
  await page.getByRole('tab',{name:'插件'}).click();
  await page.getByRole('button',{name:'配置 Echo Lab'}).click();
  await page.getByLabel('JSON 配置').fill('{ invalid');
  await page.getByRole('button',{name:'提交配置'}).click();
  await expect(page.getByRole('alert')).toHaveText('请输入有效的 JSON 对象。');
  await page.getByLabel('JSON 配置').fill('{"listen":false}');
  await page.getByRole('button',{name:'提交配置'}).click();
  await expect.poll(() => requests.find(r => r.path.endsWith('/config') && r.method === 'PUT')?.data).toEqual({listen:false});
  await page.getByRole('navigation',{name:'平台运维'}).getByRole('link',{name:'任务与审计'}).click();
  await expect(page.getByText('task-config')).toBeVisible();
});

test('电源路由关闭时仍可查看模拟虚拟机列表', async ({page}) => {
  await fixture(page);
  await page.route('**/api/v1/agents/edge/vms', route => route.fulfill({json:[
    {id:'backup-node',name:'BACKUP-NODE-01',os:'Windows',state:'off',vcpu:4,memory_gib:8,disk_gib:160},
  ]}));
  await page.route('**/api/v1/agents/edge/routes', route => route.fulfill({json:[
    {package:'com.example.presentation',method:'GET',path:'/p/com.example.presentation/vms',enabled:true,available:true},
    {package:'com.example.presentation',method:'POST',path:'/p/com.example.presentation/vms/:id/power',enabled:false,available:false},
  ]}));
  await page.goto('/#/nodes/edge');
  await expect(page.getByRole('tab',{name:'虚拟机'})).toHaveAttribute('aria-selected','true');
  await expect(page.getByText('BACKUP-NODE-01')).toBeVisible();
  await expect(page.getByText('电源操作未开放')).toBeVisible();
  await expect(page.getByRole('button',{name:'开机 BACKUP-NODE-01'})).toHaveCount(0);
});

test('窄屏导航、深色主题和删除冲突均可用', async ({page}, info) => {
  await fixture(page);
  await page.setViewportSize({width:390,height:844});
  await page.goto('/#/overview');
  await expect(page.getByRole('heading',{name:'运行总览'})).toBeVisible();
  await page.getByRole('button',{name:'启用深色主题'}).click();
  await expect(page.locator('html')).toHaveClass('dark');
  await page.getByRole('button',{name:'切换侧边导航'}).click();
  await page.getByRole('link',{name:'宿主机',exact:true}).click();
  await page.getByRole('button',{name:'总部 1',exact:true}).click();
  await page.getByRole('button',{name:'删除分组',exact:true}).click();
  const dialog=page.getByRole('dialog');
  await expect(dialog.getByRole('button',{name:'取消'})).toBeFocused();
  await dialog.getByRole('button',{name:'删除分组'}).click();
  await expect(dialog.getByRole('alert')).toHaveText('请先移动此分组的子分组');
  await dialog.getByRole('button',{name:'取消'}).click();
  await expect(page.getByRole('button',{name:'删除分组',exact:true})).toBeFocused();
  expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBe(390);
  await page.screenshot({path:info.outputPath('dark-mobile-inventory.png')});
});

test('后台页签保留宿主机筛选，关闭活动页签回到相邻页面', async ({page}) => {
  await fixture(page);
  await page.goto('/#/nodes');
  const nav=page.getByRole('navigation',{name:'工作区页签'});
  await expect(nav.getByRole('link',{name:'宿主机',exact:true})).toHaveAttribute('aria-current','page');
  const search=page.getByLabel('搜索节点或地址');
  await search.fill('北区');
  await page.getByRole('navigation',{name:'平台运维'}).getByRole('link',{name:'任务与审计'}).click();
  await expect(nav.getByRole('link',{name:'任务与审计'})).toHaveAttribute('aria-current','page');
  await nav.getByRole('link',{name:'宿主机',exact:true}).click();
  await expect(search).toHaveValue('北区');
  await page.reload();
  await expect(nav.getByRole('link',{name:'任务与审计'})).toBeVisible();
  await nav.getByRole('link',{name:'任务与审计'}).click();
  await nav.getByRole('button',{name:'关闭 任务与审计'}).click();
  await expect(nav.getByRole('link',{name:'宿主机',exact:true})).toHaveAttribute('aria-current','page');
  await expect(nav.getByRole('link',{name:'任务与审计'})).toHaveCount(0);
});

function testMachine(id:string,name:string,state='off') {
  return {id,name,os:'Windows Server',state,vcpu:4,memory_gib:8,disk_gib:160};
}

test('后台管理为每台虚拟机打开独立控制台页签',async({page},info)=>{
  await fixture(page);
  const a=testMachine('alpha','ALPHA'),b=testMachine('bravo','BRAVO','running');
  await page.route('**/api/v1/agents/edge/vms',r=>r.fulfill({json:[a,b]}));
  await page.route(/\/api\/v1\/agents\/edge\/vms\/(alpha|bravo)$/,r=>r.fulfill({json:{vm:r.request().url().endsWith('/alpha')?a:b,power_actions:[],provider:'echo-simulator'}}));
  await page.goto('/#/nodes/edge/vms');
  await page.getByRole('link',{name:'管理 ALPHA'}).click();
  await expect(page.getByRole('heading',{name:'ALPHA'})).toBeVisible();
  await page.getByRole('link',{name:'返回虚拟机列表'}).click();
  await page.getByRole('link',{name:'管理 BRAVO'}).click();
  await expect(page.getByRole('heading',{name:'BRAVO'})).toBeVisible();
  const tabs=page.getByRole('navigation',{name:'工作区页签'});
  await tabs.getByRole('link',{name:'ALPHA',exact:true}).click();
  await expect(page.getByRole('heading',{name:'ALPHA'})).toBeVisible();
  await expect(tabs.getByRole('link',{name:'BRAVO',exact:true})).toBeVisible();
  await expect(page.getByRole('region',{name:'ALPHA',exact:true})).toBeVisible();
  await page.screenshot({path:info.outputPath('admin-vm-console.png')});
});

test('用户链接打开同一控制台，电源操作通过独立的授权与任务接口',async({page})=>{
  const paths:string[]=[];
  let state='off';
  await page.route('**/api/v1/**',async r=>{
    const path=new URL(r.request().url()).pathname;
    paths.push(path);
    expect(r.request().headers().authorization).toBe('Console ticket');
    if(path.endsWith('/power')){expect(r.request().postDataJSON()).toEqual({action:'start'});state='running';return r.fulfill({status:202,json:{id:'power-task',status:'queued'}});}
    if(path.endsWith('/tasks/power-task'))return r.fulfill({json:{id:'power-task',status:'succeeded'}});
    expect(path).toBe('/api/v1/vm-console');
    return r.fulfill({json:{vm:testMachine('alpha','ALPHA',state),power_actions:state==='off'?['start']:['shutdown'],provider:'echo-simulator'}});
  });
  await page.goto('/#/console/ticket');
  await expect(page.getByRole('heading',{name:'ALPHA'})).toBeVisible();
  await expect(page.getByRole('navigation',{name:'工作区页签'})).toHaveCount(0);
  await page.getByRole('button',{name:'开机',exact:true}).click();
  await page.getByRole('dialog').getByRole('button',{name:'开机',exact:true}).click();
  await expect(page.getByText('开机已完成')).toBeVisible();
  await expect(page.getByText('运行中',{exact:true})).toBeVisible();
  expect(paths).not.toContain('/api/v1/session');
});
