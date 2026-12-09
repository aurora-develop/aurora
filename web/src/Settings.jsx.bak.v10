import React, {useEffect,useMemo,useState} from 'react'
import { Check, Copy, KeyRound, Mic2, Moon, Plus, RefreshCw, Settings2, ShieldCheck, Sun, Trash2, UserRound, X, Zap, Wifi, WifiOff, Loader2 } from 'lucide-react'
import { Badge, Button, Dialog, DialogContent, DialogDescription, DialogTitle, Input, Tabs, TabsContent, TabsList, TabsTrigger, Textarea } from './components/ui.jsx'
import { call } from './api.js'

const VOICES=['marin','cedar','nova','coral','alloy','shimmer','sage','onyx','echo','ash','ballad','fable','verse']

export default function SettingsModal({open,onOpenChange,state,preferences,setPreferences,refresh,showToast,selectedAccount}){
const [tab,setTab]=useState('account')
const [code,setCode]=useState('')
const [archiveName,setArchiveName]=useState('')
const [archiveJSON,setArchiveJSON]=useState('')
const [working,setWorking]=useState('')
const [keyName,setKeyName]=useState('')
const [keyScope,setKeyScope]=useState('new')
const [newSecret,setNewSecret]=useState('')
const [modelCounts,setModelCounts]=useState({})
const [sessionToken,setSessionToken]=useState('')
const [showAddAccount,setShowAddAccount]=useState(false)
const [checkingIds,setCheckingIds]=useState({})

const accounts=state?.accounts||[]
const directory=state?.accountDirectory||[]
const keys=state?.keys||[]
const connected=accounts.filter(a=>a.id!=='demo')

useEffect(()=>{
  if(!open)return
  let alive=true
  Promise.allSettled(connected.map(async a=>({id:a.id,result:await call(`/panel/accounts/${a.id}/models`)}))).then(list=>{
    if(!alive)return
    setModelCounts(old=>({...old,...Object.fromEntries(list.filter(x=>x.status==='fulfilled').map(x=>[x.value.id,x.value.result.data?.length??0]))}))
  })
  return()=>{alive=false}
},[open,accounts.map(a=>a.id).join(',')])

async function save(patch){
  const merged={...preferences,...patch}
  try{
    setWorking('prefs')
    const p=await call('/panel/preferences',{method:'POST',body:merged})
    setPreferences(p)
    showToast('تنظیمات ذخیره شد')
  }catch(e){showToast(e.message,'error')}finally{setWorking('')}
}

async function addArchive(e){
  e.preventDefault()
  try{
    setWorking('archive')
    await call('/panel/session-archives',{method:'POST',body:{label:archiveName,sessionJson:archiveJSON}})
    setArchiveName('')
    setArchiveJSON('')
    await refresh()
    showToast('اطلاعات حساب بایگانی شد؛ API هنوز متصل نیست.')
  }catch(e){showToast(e.message,'error')}finally{setWorking('')}
}

async function addGateway(e){
  e.preventDefault()
  try{
    setWorking('gateway')
    await call('/panel/accounts',{method:'POST',body:{code}})
    setCode('')
    await refresh()
    showToast('درگاه متصل شد')
  }catch(e){showToast(e.message,'error')}finally{setWorking('')}
}

async function addSession(e){
  e.preventDefault()
  try{
    setWorking('session')
    const data=await call('/panel/accounts/session',{method:'POST',body:{session_token:sessionToken}})
    setSessionToken('')
    setShowAddAccount(false)
    await refresh()
    showToast(data.message||'حساب متصل شد')
  }catch(e){showToast(e.message,'error')}finally{setWorking('')}
}

async function removeAccount(row){
  if(!confirm(`«${row.label}» حذف شود؟`))return
  try{
    setWorking(row.id)
    if(row.kind==='archive')await call(`/panel/session-archives/${row.id}`,{method:'DELETE'})
    else if(row.kind==='gateway'||row.kind==='session')await call(`/panel/accounts/${row.id}`,{method:'DELETE'})
    else return
    if(preferences.selectedAccount===row.id)await save({selectedAccount:'demo'})
    await refresh()
    showToast('حساب از فهرست حذف شد')
  }catch(e){showToast(e.message,'error')}finally{setWorking('')}
}

async function checkAccount(id){
  try{
    setCheckingIds(prev=>({...prev,[id]:true}))
    const r=await call(`/panel/accounts/${id}/models`)
    const count=r.data?.length??0
    setModelCounts(p=>({...p,[id]:count}))
    showToast(`بررسی کامل شد — ${count} مدل در دسترس`)
  }catch(e){
    showToast(`خطا: ${e.message}`,'error')
    setModelCounts(p=>({...p,[id]:0}))
  }finally{
    setCheckingIds(prev=>{const n={...prev};delete n[id];return n})
  }
}

async function inspectModels(id){
  try{
    setWorking(id)
    const r=await call(`/panel/accounts/${id}/models`)
    setModelCounts(p=>({...p,[id]:r.data?.length??0}))
    showToast('فهرست مدل‌ها به‌روز شد')
  }catch(e){showToast(e.message,'error')}finally{setWorking('')}
}

async function addKey(e){
  e.preventDefault()
  if(!connected.some(a=>a.id===selectedAccount)){showToast('ابتدا یک حساب متصل را انتخاب کن','error');return}
  try{
    setWorking('key')
    const data=await call('/panel/keys',{method:'POST',body:{title:keyName,account:selectedAccount,scope:keyScope,target:keyScope==='chat'?(state?.chats||[]).find(c=>c.account===selectedAccount)?.id:null}})
    setNewSecret(data.secret)
    setKeyName('')
    await refresh()
  }catch(e){showToast(e.message,'error')}finally{setWorking('')}
}

async function revokeKey(id){
  if(!confirm('این کلید باطل شود؟'))return
  try{
    await call(`/panel/keys/${id}`,{method:'DELETE'})
    await refresh()
    showToast('کلید باطل شد')
  }catch(e){showToast(e.message,'error')}
}

const fields = useMemo(()=>[
  {key:'account',name:'حساب‌ها',icon:UserRound},
  {key:'general',name:'عمومی',icon:Settings2},
  {key:'voice',name:'صدا و زبان',icon:Mic2},
  {key:'api',name:'کلیدهای API',icon:KeyRound}
],[])

return (
<Dialog open={open} onOpenChange={onOpenChange}>
  <DialogContent className="settings-dialog">
    <button className="dialog-x" onClick={()=>onOpenChange(false)}><X size={18}/></button>
    <div className="settings-head">
      <div className="settings-mark"><Settings2 size={24}/></div>
      <div>
        <h2>تنظیمات chatgptclone</h2>
        <p>مدیریت حساب، ظاهر، صدا و دسترسی برنامه‌ها</p>
      </div>
    </div>
    <Tabs value={tab} onValueChange={setTab} className="settings-tabs-root">
      <TabsList className="settings-tabs">
        {fields.map(item=>{
          const Icon=item.icon
          return <TabsTrigger key={item.key} value={item.key} className="ui-tabs-trigger">
            <span style={{display:'inline-flex',alignItems:'center',gap:'8px'}}>
              <Icon size={15}/>
              {item.name}
            </span>
          </TabsTrigger>
        })}
      </TabsList>

      <div className="settings-panels">
        {/* === تب حساب‌ها === */}
        <TabsContent value="account">
          <div className="settings-section" style={{borderBottom:0,marginBottom:0}}>
            <div style={{display:'flex',justifyContent:'space-between',alignItems:'center',marginBottom:'16px'}}>
              <h3 style={{margin:0}}>حساب‌های شما</h3>
              <Button size="sm" onClick={()=>setShowAddAccount(!showAddAccount)} disabled={!!working}>
                <Plus size={15}/>
                حساب جدید
              </Button>
            </div>
            <p style={{color:'var(--muted)',fontSize:'11px',margin:'0 0 16px'}}>
              همه حساب‌ها در یک فهرست؛ وضعیت اتصال و تعداد مدل‌ها نمایش داده می‌شود.
            </p>

            {/* پنل افزودن حساب */}
            {showAddAccount && (
              <div style={{
                background:'var(--surface2)',
                border:'1px solid var(--line2)',
                borderRadius:'13px',
                padding:'18px',
                marginBottom:'18px'
              }}>
                <h4 style={{margin:'0 0 12px',fontSize:'13px',color:'var(--accent)'}}>
                  <Wifi size={15} style={{display:'inline',marginLeft:'6px'}}/>
                  اتصال مستقیم با Session Token
                </h4>
                <p style={{fontSize:'11px',color:'var(--muted)',margin:'0 0 12px',lineHeight:'1.7'}}>
                  session token را از cookie مرورگر ChatGPT کپی کنید:
                  <br/>
                  chatgpt.com → F12 → Application → Cookies → __Secure-next-auth.session-token
                </p>
                <form onSubmit={addSession} style={{display:'flex',flexDirection:'column',gap:'10px'}}>
                  <Textarea
                    value={sessionToken}
                    onChange={e=>setSessionToken(e.target.value)}
                    placeholder="eyJhbGciOi... (مقدار __Secure-next-auth.session-token)"
                    rows={3}
                    required
                    style={{direction:'ltr',fontFamily:'monospace',fontSize:'11px'}}
                  />
                  <div style={{display:'flex',gap:'8px'}}>
                    <Button type="submit" size="sm" disabled={!!working||!sessionToken.trim()}>
                      {working==='session'?<Loader2 size={15} className="animate-spin"/>:<Zap size={15}/>}
                      بررسی و اتصال
                    </Button>
                    <Button type="button" size="sm" variant="outline" onClick={()=>{setShowAddAccount(false);setSessionToken('')}}>
                      انصراف
                    </Button>
                  </div>
                </form>
              </div>
            )}

            {/* جدول حساب‌ها */}
            <div className="account-table">
              <div className="account-row table-head">
                <div>حساب</div>
                <div>وضعیت</div>
                <div>مدل‌ها</div>
                <div>عملیات</div>
              </div>
              {directory.map(row=>{
                const isChecking=checkingIds[row.id]
                const modelCount=modelCounts[row.id]??row.modelCount??'—'
                const isConnected=row.apiConnected
                return (
                  <div key={row.id} className="account-row">
                    <div className="account-identity">
                      <strong>{row.label}</strong>
                      <small>{row.planType||(row.kind==='demo'?'نمونه':'—')}</small>
                    </div>
                    <div>
                      {isConnected?(
                        <Badge tone="success">
                          <Wifi size={11} style={{display:'inline',marginLeft:'4px'}}/>
                          متصل
                        </Badge>
                      ):row.kind==='archive'?(
                        <Badge tone="muted">بایگانی</Badge>
                      ):(
                        <Badge tone="muted">
                          <WifiOff size={11} style={{display:'inline',marginLeft:'4px'}}/>
                          نمایشی
                        </Badge>
                      )}
                    </div>
                    <div className="model-count">
                      {isChecking?<Loader2 size={13} className="animate-spin"/>:modelCount}
                    </div>
                    <div className="account-actions">
                      {isConnected&&(
                        <button
                          title="بررسی اتصال"
                          onClick={()=>checkAccount(row.id)}
                          disabled={isChecking}
                          style={isChecking?{opacity:.5}:{}}
                        >
                          {isChecking?<Loader2 size={15} className="animate-spin"/>:<RefreshCw size={15}/>}
                        </button>
                      )}
                      {row.kind!=='demo'&&(
                        <button title="حذف" onClick={()=>removeAccount(row)}>
                          <Trash2 size={15}/>
                        </button>
                      )}
                    </div>
                  </div>
                )
              })}
            </div>

            {/* بایگانی و درگاه */}
            <div style={{marginTop:'24px',display:'grid',gridTemplateColumns:'1fr 1fr',gap:'16px'}}>
              <div>
                <h4 style={{margin:'0 0 8px',fontSize:'12px'}}>بایگانی JSON حساب</h4>
                <p style={{fontSize:'10px',color:'var(--muted)',margin:'0 0 10px',lineHeight:'1.6'}}>
                  فایل نشست به‌صورت رمزنگاری‌شده بایگانی می‌شود.
                </p>
                <form onSubmit={addArchive} className="settings-form">
                  <Input value={archiveName} onChange={e=>setArchiveName(e.target.value)} placeholder="نام حساب" required/>
                  <Textarea value={archiveJSON} onChange={e=>setArchiveJSON(e.target.value)} rows={3} placeholder="{ ... }" required/>
                  <Button size="sm" disabled={!!working} type="submit">ثبت بایگانی</Button>
                </form>
              </div>
              <div>
                <h4 style={{margin:'0 0 8px',fontSize:'12px'}}>اتصال درگاه موجود</h4>
                <p style={{fontSize:'10px',color:'var(--muted)',margin:'0 0 10px',lineHeight:'1.6'}}>
                  روش اتصال فعلی پروژه بدون تغییر باقی مانده است.
                </p>
                <form onSubmit={addGateway} className="settings-form">
                  <Input value={code} onChange={e=>setCode(e.target.value)} placeholder="کد اتصال درگاه" required/>
                  <Button size="sm" disabled={!!working} type="submit">اتصال درگاه</Button>
                </form>
              </div>
            </div>
          </div>
        </TabsContent>

        {/* === تب عمومی === */}
        <TabsContent value="general">
          <div className="settings-section">
            <h3>ظاهر برنامه</h3>
            <p>ظاهر انتخابی در کل پنل اعمال می‌شود.</p>
            <div className="theme-grid">
              <button className={`theme-option ${preferences.theme==='light'?'selected':''}`} onClick={()=>save({theme:'light'})}>
                <Sun size={16}/> روشن
              </button>
              <button className={`theme-option ${preferences.theme==='dark'?'selected':''}`} onClick={()=>save({theme:'dark'})}>
                <Moon size={16}/> تیره
              </button>
            </div>
          </div>
          <div className="settings-section">
            <h3>حساب پیش‌فرض</h3>
            <p>این حساب برای تمام ابزارهای چت، تصویر، صدا و فایل انتخاب می‌شود.</p>
            <select value={preferences.selectedAccount} onChange={e=>save({selectedAccount:e.target.value})} className="ui-input settings-select">
              {accounts.map(a=><option key={a.id} value={a.id}>{a.label}{a.demo?' (نمایشی)':''}</option>)}
            </select>
            <p className="settings-tip">حساب بایگانی‌شده اتصال API فعال ندارد و در این فهرست انتخاب نمی‌شود.</p>
          </div>
        </TabsContent>

        {/* === تب صدا === */}
        <TabsContent value="voice">
          <div className="settings-section">
            <h3>زبان تبدیل صوت به متن</h3>
            <select value={preferences.language} className="ui-input settings-select" onChange={e=>save({language:e.target.value})}>
              <option value="fa">فارسی (fa)</option>
              <option value="en">English</option>
              <option value="ar">العربية</option>
              <option value="auto">تشخیص خودکار</option>
            </select>
          </div>
          <div className="settings-section">
            <h3>مدل و صدای خروجی</h3>
            <p>برای تلفظ طبیعی‌تر فارسی، مدل گفتاری با قابلیت دستور تلفظ انتخاب کن.</p>
            <div className="settings-two-cols">
              <select className="ui-input settings-select" value={preferences.speechModel} onChange={e=>save({speechModel:e.target.value})}>
                <option value="gpt-4o-mini-tts">gpt-4o-mini-tts (پیشنهادی)</option>
                <option value="tts-1">tts-1</option>
                <option value="tts-1-hd">tts-1-hd</option>
              </select>
              <select className="ui-input settings-select" value={preferences.voice} onChange={e=>save({voice:e.target.value})}>
                {VOICES.map(v=><option key={v}>{v}</option>)}
              </select>
            </div>
          </div>
          <div className="settings-section">
            <label className="settings-switch">
              <input type="checkbox" checked={!!preferences.autoSpeak} onChange={e=>save({autoSpeak:e.target.checked})}/>
              <span>پخش صوتی پاسخ‌های متنی پس از دریافت</span>
            </label>
          </div>
        </TabsContent>

        {/* === تب API === */}
        <TabsContent value="api">
          <div className="settings-section">
            <h3>ساخت کلید API</h3>
            <p>کلید برای حساب پیش‌فرض انتخاب‌شده صادر می‌شود و فقط یک بار نمایش داده می‌شود.</p>
            <form onSubmit={addKey} className="settings-form">
              <Input value={keyName} onChange={e=>setKeyName(e.target.value)} placeholder="عنوان کلید، مثلاً وب‌سایت دوم" required/>
              <select className="ui-input settings-select" value={keyScope} onChange={e=>setKeyScope(e.target.value)}>
                <option value="new">گفت‌وگوهای جدید</option>
                <option value="chat">گفت‌وگوی موجود</option>
              </select>
              <Button disabled={!!working||!connected.some(a=>a.id===selectedAccount)} type="submit">
                <KeyRound size={16}/> ساخت کلید
              </Button>
            </form>
            {newSecret&&(
              <div className="key-secret">
                <small>این کلید فقط همین یک‌بار نمایش داده می‌شود.</small>
                <code dir="ltr">{newSecret}</code>
                <Button size="sm" variant="outline" onClick={()=>navigator.clipboard.writeText(newSecret).then(()=>showToast('کپی شد'))}>
                  <Copy size={14}/> کپی
                </Button>
              </div>
            )}
          </div>
          <div className="settings-section">
            <h3>کلیدهای موجود</h3>
            <div className="key-list">
              {keys.length===0&&<p>هنوز کلیدی ساخته نشده است.</p>}
              {keys.map(k=>(
                <div className="key-row" key={k.id}>
                  <span>{k.title}<small>{k.prefix}•••• · {k.scope}</small></span>
                  <Badge tone={k.revoked?'muted':'success'}>{k.revoked?'باطل':'فعال'}</Badge>
                  {!k.revoked&&<button title="باطل کردن" onClick={()=>revokeKey(k.id)}><Trash2 size={17}/></button>}
                </div>
              ))}
            </div>
          </div>
        </TabsContent>
      </div>
    </Tabs>
  </DialogContent>
</Dialog>
)
}
