// SPDX-License-Identifier: AGPL-3.0-only
// Software inventory UI contract test with a simulated Core bridge.
const fs=require('fs'),http=require('http'),path=require('path')
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright')
const status=require('./mock-status.cjs')
const root=path.resolve(process.env.VITE_OUT_DIR||path.join(__dirname,'../dist-tauri')),out=process.env.CLASSAEGIS_PREVIEW_DIR||path.resolve('out/design-preview')
fs.mkdirSync(out,{recursive:true})
const server=http.createServer((req,res)=>{const file=path.resolve(root,'.'+(req.url==='/'?'/index.html':req.url.split('?')[0]));if(!file.startsWith(root+path.sep))return res.writeHead(403).end();fs.readFile(file,(e,d)=>{if(e)return res.writeHead(404).end();res.setHeader('Content-Type',file.endsWith('.js')?'text/javascript':file.endsWith('.css')?'text/css':'text/html');res.end(d)})})
;(async()=>{
 await new Promise(r=>server.listen(19231,'127.0.0.1',r));const browser=await chromium.launch({channel:'msedge',headless:true})
 try{
  const page=await browser.newPage({viewport:{width:1120,height:780},colorScheme:'dark'}),errors=[]
  page.on('pageerror',e=>errors.push(e.message))
  await page.addInitScript(status=>{
   window.calls=[];window.mockTasks=[];window.failSoftware=false
   window.ocm={getStatus:async()=>status,getAppInfo:async()=>({version:'0.1.9'}),minimizeWindow(){},closeWindow(){},listTasks:async()=>({tasks:JSON.parse(JSON.stringify(mockTasks))}),startTask:async(type,payload,confirmed)=>{
    calls.push({type,payload,confirmed})
    const action=type==='SOFTWARE_OPEN'||type==='SOFTWARE_UNINSTALL'
    const task={id:'software-'+calls.length,type,status:!action&&failSoftware?'FAILED':'SUCCESS',createdAt:Date.now(),result:action?{id:payload.id,started:true}:failSoftware?undefined:{items:[
      {id:'app-edge',name:'Microsoft Edge',version:'142.0.1',publisher:'Microsoft Corporation',source:'desktop',scopes:['machine'],installDate:'2026-10-31',estimatedSizeBytes:180*1024*1024,iconData:'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jXioAAAAASUVORK5CYII=',canOpen:true,canUninstall:true},
      {id:'app-vlc',name:'VLC media player',version:'3.0.21',publisher:'VideoLAN',source:'desktop',scopes:['loadedUser'],installDate:'2026-09-08',estimatedSizeBytes:95*1024*1024},
      {id:'app-teams',name:'Microsoft Teams',version:'2412',publisher:'Microsoft',source:'store',scopes:['allUsers'],estimatedSizeBytes:220*1024*1024},
      {id:'app-class',name:'课堂白板',version:'5.4',publisher:'课佑',source:'store',scopes:['currentUser']}
    ],count:4,desktopCount:2,storeCount:2,knownSizeBytes:495*1024*1024,sizeKnownCount:3,collectedAt:'2026-11-13T10:30:00Z',coverage:['machine','loadedUsers','store-allUsers'],warnings:[],partial:false,truncated:false}}
    if(type==='SOFTWARE_OPEN'){task.status='EXECUTING';delete task.result}
    mockTasks.unshift(task);return task
   }}
  },status)
  const assert=(ok,msg)=>{if(!ok)throw Error(msg);console.log('PASS: '+msg)}
  await page.goto('http://127.0.0.1:19231')
  await page.getByRole('navigation').getByRole('button',{name:'软件管理',exact:true}).click()
  await page.getByRole('button',{name:'查看已装软件',exact:true}).click()
  await page.getByRole('heading',{name:'已安装软件',exact:true}).waitFor()
  await page.locator('.app-total').filter({hasText:/4\s*项/}).waitFor()
  assert((await page.locator('.app-total').innerText()).includes('4项'),'summary shows returned application count')
  assert(await page.getByRole('row').count()===5,'software table renders returned application rows')
  const sourceText=await page.locator('.source-breakdown').innerText()
  assert(/桌面软件\s*2/.test(sourceText)&&/Store 应用\s*2/.test(sourceText),'source summary uses returned counts')
  await page.getByLabel('搜索软件').fill('VLC')
  assert(await page.getByRole('row').count()===2,'search filters by application name')
  await page.getByLabel('搜索软件').fill('')
  await page.getByLabel('软件来源').selectOption('store')
  assert(await page.getByRole('row').count()===3,'source filter keeps Store applications')
  await page.getByRole('button',{name:'查看 Microsoft Teams 详情'}).click()
  await page.getByRole('dialog').waitFor()
  assert((await page.getByRole('dialog').innerText()).includes('Microsoft Teams'),'software details dialog shows the selected item')
  await page.getByRole('button',{name:'关闭详情'}).click()
  await page.getByLabel('软件来源').selectOption('all')
  const icon=page.getByRole('img',{name:'Microsoft Edge 图标'})
  assert(await icon.evaluate(async img=>{await img.decode();return img.naturalWidth>0}),'software icon decodes from the inventory result')
  await page.getByRole('button',{name:'打开 Microsoft Edge'}).click()
  await page.waitForFunction(()=>window.calls.some(call=>call.type==='SOFTWARE_OPEN'))
  assert(await page.evaluate(()=>calls.some(call=>call.type==='SOFTWARE_OPEN'&&call.payload.id==='app-edge'&&!call.confirmed)),'open action is submitted with the selected app id')
  assert(await page.getByRole('button',{name:'卸载 Microsoft Edge'}).isDisabled(),'row actions are disabled while an open task is running')
  await page.evaluate(()=>Object.assign(mockTasks.find(t=>t.type==='SOFTWARE_OPEN'),{status:'SUCCESS',result:{id:'app-edge',started:true}}))
  await page.getByText('已启动应用',{exact:true}).waitFor()
  await page.getByRole('button',{name:'卸载 Microsoft Edge'}).click()
  await page.getByRole('button',{name:'启动卸载程序'}).click()
  await page.waitForFunction(()=>window.calls.some(call=>call.type==='SOFTWARE_UNINSTALL'))
  assert(await page.evaluate(()=>calls.some(call=>call.type==='SOFTWARE_UNINSTALL'&&call.payload.id==='app-edge'&&call.confirmed)),'confirmed uninstall is submitted with the selected app id')
  await page.screenshot({path:path.join(out,'software-inventory-dark-success.png')})
  await page.locator('button[aria-label="卸载 Microsoft Edge"]:enabled').waitFor()
  await page.evaluate(()=>{window.failSoftware=true})
  await page.getByRole('button',{name:'刷新软件列表',exact:true}).click()
  const failure=page.getByRole('alert').filter({hasText:'软件清单读取失败'})
  await failure.waitFor()
  assert(await failure.isVisible(),'software read failure is visible')
  await page.screenshot({path:path.join(out,'software-inventory-dark-failure.png')})
  assert(!errors.length,'no Vue runtime errors: '+errors.join(';'))
 }finally{await browser.close();server.close()}
})().catch(e=>{console.error(e);server.close();process.exitCode=1})
