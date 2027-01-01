// SPDX-License-Identifier: AGPL-3.0-only
// Real Vue rendering with a simulated local bridge; never scans or cleans this PC.
const fs=require('fs'),http=require('http'),path=require('path')
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright')
const status=require('./mock-status.cjs')
const root=path.resolve(process.env.VITE_OUT_DIR||path.join(__dirname,'../dist-tauri')),out=process.env.CLASSAEGIS_PREVIEW_DIR||path.resolve('out/design-preview')
fs.mkdirSync(out,{recursive:true})
const server=http.createServer((req,res)=>{const file=path.resolve(root,'.'+(req.url==='/'?'/index.html':req.url.split('?')[0]));if(!file.startsWith(root+path.sep))return res.writeHead(403).end();fs.readFile(file,(e,d)=>{if(e)return res.writeHead(404).end();res.setHeader('Content-Type',file.endsWith('.js')?'text/javascript':file.endsWith('.css')?'text/css':'text/html');res.end(d)})})
;(async()=>{
 await new Promise(r=>server.listen(19230,'127.0.0.1',r));const browser=await chromium.launch({channel:'msedge',headless:true})
 try{
 const page=await browser.newPage({viewport:{width:1120,height:780},colorScheme:'dark'}),errors=[]
 page.on('pageerror',e=>errors.push(e.message))
 await page.addInitScript(status=>{
  window.mockTasks=[];window.unknown=false;window.fail=false;window.seq=0;window.hardwareReads=0
  window.ocm={getStatus:async()=>status,getAppInfo:async()=>({version:'0.1.8'}),minimizeWindow(){},closeWindow(){},getHardwareUsage:async()=>({capturedAt:Date.now(),cpuLoad:42}),listTasks:async()=>({tasks:JSON.parse(JSON.stringify(mockTasks))}),startTask:async(type,payload)=>{
   const t={id:'preview-'+(++seq),type,status:window.fail?'FAILED':'SUCCESS',createdAt:Date.now(),updatedAt:Date.now(),code:window.fail?'E_FAILED':'',message:window.fail?'模拟读取失败':''}
   const data={AV_STATUS:{scanning:true,db:{loaded:true,version:12}},AV_DB_INFO:{loaded:true,version:'ClamAV 1.4.3/27500/2026-11-12',deployment:'embedded',mode:'offline'},AV_QUARANTINE_LIST:{items:[]},POPUP_STATUS:{enabled:true,watching:true,rules:{block:24,whitelist:6},stats:{blockedTotal:37}},POPUP_GET_EVENTS:{events:[{time:'2026-11-12 20:36',pid:12,process:'UpdateHelper.exe',title:'软件更新提醒',action:'hide'}]},DISPLAY_LIST:{displays:[{name:'DELL U2723QE',active:true,instanceName:'DISPLAY\\DEL4231\\001'}]},DISPLAY_ADAPTERS:{adapters:[{name:'Intel UHD Graphics',status:'OK',currentWidth:3840,currentHeight:2160,refreshRate:60}]},DISPLAY_EDID:{edid:[{name:'DELL U2723QE',manufacturer:'DEL',valid:true}]},AUDIO_LIST_DEVICES:{devices:[{name:'Realtek High Definition Audio',status:'OK'}]},CAMERA_LIST:{devices:[{name:'USB Camera',status:'OK'}]},WOL_ARP:{count:3,hosts:[{ip:'192.168.1.1',mac:'AA-BB-CC-00-00-01'},{ip:'192.168.1.22',mac:'AA-BB-CC-00-00-02'},{ip:'192.168.1.35',mac:'AA-BB-CC-00-00-03'}]},DEVICE_INFO:{computer:'CLASSROOM-01',os:{caption:'Windows 11 专业版',version:'10.0.26100'},memoryBytes:17179869184,cpu:[{cores:8}],disks:[{deviceId:'C:',size:512*1024**3,freeSpace:186*1024**3}]},PROC_LIST:{processes:[{pid:12,process:'msedge.exe',workingSet:724*1024**2},{pid:23,process:'教学课件.exe',workingSet:486*1024**2},{pid:32,process:'explorer.exe',workingSet:198*1024**2},{pid:45,process:'ClassAegisService.exe',workingSet:86*1024**2},{pid:55,process:'core.exe',workingSet:24*1024**2}]},MESSAGE_STATUS:{items:[]}}
   t.result=data[type]||{}
   if(type==='DEVICE_INFO'&&payload.hardware){window.hardwareReads++;t.result={computer:{Name:'CLASSROOM-01'},boards:[],monitors:[{Name:'DELL U2723QE',Active:true}],sound:[{Name:'Realtek High Definition Audio'}]}}
   if(type==='AV_SCAN'){t.status='EXECUTING';delete t.result;t.progress={percent:38,processed:18642,threats:0}}
   if(type==='CLEAN_SCAN'){const sizes=[812*1024**2,486*1024**2,48*1024**2,24*1024**2,12*1024**2];t.result={scanId:t.id,totalBytes:payload.categories.reduce((s,id,i)=>s+sizes[i%sizes.length],0),totalFiles:3624,durationMs:4260,categories:payload.categories.map((id,i)=>({id,bytes:sizes[i%sizes.length],files:Math.round(3624/payload.categories.length)}))}}
   if(window.fail){t.status='FAILED';delete t.result;delete t.progress}
   if(window.unknown){t.status='EXECUTING';delete t.result;delete t.progress}
   mockTasks.unshift(t);return t
 },cancelTask:async(id)=>{mockTasks.find(t=>t.id===id).status='CANCELLED';return{}}}
 },status)
 const assert=(ok,msg)=>{if(!ok)throw Error(msg);console.log('PASS: '+msg)}
 const nav=label=>page.getByRole('navigation').getByRole('button',{name:label,exact:true}).click()
 const headings={'扫描垃圾':'垃圾扫描','设置拦截':'拦截设置','拦截规则':'规则与白名单'};
 const open=async(navLabel,label)=>{await nav(navLabel);const entry=page.getByRole('button',{name:label,exact:true});if(await entry.count())await entry.click();else await page.locator('.tool-card,.feature-card').filter({hasText:label}).click();await page.getByRole('heading',{name:headings[label]||label,level:1,exact:true}).waitFor()}
 const scanCleanup=()=>page.getByRole('button',{name:'扫描所选项目',exact:true}).click()
 const screenshot=slug=>page.screenshot({path:path.join(out,slug+'.png')})
 const fits=async()=>page.locator('.workspace-body').evaluate(el=>el.scrollWidth<=el.clientWidth)
 await page.goto('http://127.0.0.1:19230')
 await open('杀毒','快速查杀')
 await page.locator('.ring-center').getByText('38%',{exact:true}).waitFor()
 assert((await page.locator('.ring-center').innerText()).includes('38%'),'ring maps actual progress')
 assert((await page.locator('.metrics').innerText()).includes('18,642'),'scan metrics use live processed count')
 assert((await page.locator('.metrics').innerText()).includes('—'),'unavailable duration and bytes stay unknown')
 await screenshot('scan-workbench-dark')
 await page.evaluate(()=>{const t=mockTasks.find(t=>t.type==='AV_SCAN');t.status='SUCCESS';t.result={scannedFiles:49283,scannedBytes:628*1024**2,threatsTotal:2,durationMs:84321,cancelled:false}})
 await page.getByRole('button',{name:'刷新任务',exact:true}).click()
 await page.locator('.stage-copy h2').filter({hasText:'扫描完成'}).waitFor()
 assert((await page.locator('.stage-copy h2').innerText()).includes('扫描完成'),'completed scan has clear terminal heading')
 assert((await page.locator('.risk').innerText()).includes('2'),'threat count visually highlighted')
 await page.evaluate(()=>{mockTasks.find(t=>t.type==='AV_SCAN').result.cancelled=true})
 await page.getByRole('button',{name:'刷新任务',exact:true}).click()
 await page.locator('.stage-copy h2').filter({hasText:'扫描已停止'}).waitFor()
 assert((await page.locator('.stage-copy h2').innerText()).includes('扫描已停止'),'cancelled result never appears as completed scan')
 await open('清理','扫描垃圾')
 assert(await page.evaluate(()=>!mockTasks.some(t=>t.type==='CLEAN_SCAN')),'opening cleanup leaves scanning to the user')
 await scanCleanup()
 await page.waitForFunction(()=>document.querySelectorAll('.ring-segment').length===5)
 assert(await page.locator('.ring-segment').count()===5,'cleanup donut uses all returned categories')
 assert((await page.locator('.ring-center').innerText()).includes('1.35 GB'),'cleanup total uses bytes from receipt')
 await screenshot('cleanup-workbench-dark')
 await open('弹窗拦截','设置拦截');await page.locator('.protection-symbol').filter({hasText:'已开启'}).waitFor();assert(true,'protection symbol maps actual enabled state');await screenshot('popup-workbench-dark')
 await open('工具箱','进程管理');await page.locator('.rank-row').last().waitFor();assert(await page.locator('.rank-row').count()===5,'process memory ranking uses process rows');await screenshot('process-workbench-dark')
 await open('工具箱','硬件清单')
 const inventory=page.getByRole('region',{name:'本机配置',exact:true})
 await inventory.getByText('DELL U2723QE',{exact:true}).waitFor()
 assert(await page.evaluate(()=>window.hardwareReads===1),'hardware inventory uses DEVICE_INFO in hardware mode')
 await screenshot('hardware-workbench-dark')
 await inventory.getByRole('navigation',{name:'硬件分类'}).getByRole('button',{name:'网络与音频',exact:true}).click()
 await inventory.getByText('Realtek High Definition Audio',{exact:true}).waitFor()
 assert(!(await inventory.getByText('DELL U2723QE',{exact:true}).isVisible()),'changing hardware category replaces the overview')
 await open('工具箱','网络诊断');await page.locator('.host-list>div').last().waitFor();assert(await page.locator('.host-list>div').count()===3,'network map lists actual ARP hosts');await screenshot('network-workbench-dark')
 await open('工具箱','设备审计');await page.locator('.audit-stage').getByText('CLASSROOM-01',{exact:true}).waitFor();assert(true,'device overview uses computer inventory');await screenshot('audit-workbench-dark')
 await open('工具箱','远程唤醒');await screenshot('wake-workbench-dark')
 await open('工具箱','消息通知');await page.getByLabel('消息标题',{exact:true}).fill('课堂通知');await page.getByLabel('消息正文',{exact:true}).fill('同学们，请准备好课本。\n五分钟后开始上课。');await screenshot('message-workbench-dark')
 await page.getByLabel('消息正文',{exact:true}).fill('<script>window.previewInjected=true</script>');assert(await page.evaluate(()=>!window.previewInjected),'message preview renders literal text safely')
 for(const mode of ['marquee','fullscreen','toast','blink','typewriter']){await page.getByLabel('显示模式',{exact:true}).selectOption(mode);assert(await page.locator('.preview-screen').evaluate((el,m)=>el.classList.contains(m),mode),'message preview applies '+mode+' layout')}
 await page.getByRole('button',{name:'设置',exact:true}).click();await page.getByRole('radio',{name:'浅色模式'}).check()
 await open('清理','扫描垃圾');await page.getByRole('img',{name:/垃圾分类占用，共/}).waitFor();await screenshot('cleanup-workbench-light')
 await page.setViewportSize({width:820,height:560});assert(await fits(),'cleanup fits minimum window');await screenshot('cleanup-workbench-small')
 await open('工具箱','消息通知');assert(await fits(),'message editor fits minimum window')
 for(const [n,e] of [['杀毒','快速查杀'],['杀毒','病毒库管理'],['杀毒','隔离区'],['杀毒','扫描记录'],['清理','系统垃圾'],['清理','应用缓存'],['清理','清理记录'],['弹窗拦截','设置拦截'],['弹窗拦截','拦截规则'],['弹窗拦截','拦截记录'],['工具箱','进程管理'],['工具箱','硬件清单'],['工具箱','网络诊断'],['工具箱','设备审计'],['工具箱','远程唤醒']]){await open(n,e);assert(await fits(),e+' fits minimum window')}
 await page.evaluate(()=>{window.fail=true;window.mockTasks=[]});await open('杀毒','快速查杀');await page.locator('.stage-copy h2').filter({hasText:'扫描失败'}).waitFor();assert(!(await page.locator('.ring-center').innerText()).includes('100%'),'failed scan is labelled and does not fabricate completion')
 await page.evaluate(()=>{window.fail=false;window.unknown=true;window.mockTasks=[]});await open('清理','扫描垃圾');await scanCleanup();await page.getByRole('img',{name:'尚未扫描，容量未知'}).waitFor();assert(await page.locator('.ring-segment').count()===0,'missing cleanup data produces no invented chart segments');assert((await page.locator('.ring-center').innerText()).includes('—'),'missing cleanup capacity stays unknown')
 assert(!errors.length,'no Vue runtime errors: '+errors.join(';'))
 }finally{await browser.close();server.close()}
})().catch(e=>{console.error(e);server.close();process.exitCode=1})
