import React,{useState,useEffect,useRef,useMemo,useCallback} from 'react'
import {gsap} from 'gsap'
import {animate} from 'animejs'
import {ArrowUp,AudioLines,Check,ChevronDown,ChevronLeft,Copy,Download,FileAudio,FilePlus,FileText,Image as ImageIcon,ImagePlus,ImageUp,LoaderCircle,Menu,MessageCircle,Mic,MicOff,Moon,MoreHorizontal,Pin,Pencil,Archive,ArchiveRestore,Lock,Unlock,Share2,Paperclip,Plus,RefreshCcw,Settings2,Sparkles,Square,Sun,Trash2,Volume2,WandSparkles,X} from 'lucide-react'
import SettingsModal from './Settings.jsx'
import Annotator from './Annotator.jsx'
import {Badge,Button,Input,Textarea,Dropdown,DropdownTrigger,DropdownContent,DropdownItem,DropdownSeparator} from './components/ui.jsx'
import {call,setCsrf,streamChat} from './api.js'
import {putMedia,getMedia,imageResults,downloadBlob,getTimeline,saveTimeline} from './media.js'

const MODES=[
 {id:'chat',name:'گفت‌وگو',desc:'متن و پرسش آزاد',icon:MessageCircle},
 {id:'image',name:'ساخت تصویر',desc:'تولید تصویر با توضیح',icon:ImagePlus},
 {id:'edit',name:'ویرایش تصویر',desc:'علامت‌گذاری بخش دلخواه تصویر',icon:WandSparkles},
 {id:'variation',name:'تنوع تصویر',desc:'نسخه‌های تازه از عکس',icon:ImageIcon},
 {id:'speech',name:'تبدیل متن به صدا',desc:'تلفظ، گوینده و دانلود',icon:Volume2},
 {id:'voice',name:'مکالمه صوتی',desc:'گفتار، پاسخ متنی و پاسخ صوتی',icon:Mic},
 {id:'transcriptions',name:'تبدیل صدا به متن',desc:'فایل صوتی یا صدای ضبط‌شده',icon:AudioLines},
 {id:'files',name:'افزودن فایل',desc:'آپلود و دریافت شناسه فایل',icon:Paperclip},
 {id:'responses',name:'پاسخ پیشرفته',desc:'Responses API',icon:Sparkles},
 {id:'tools',name:'ابزارهای تابعی',desc:'درخواست Function Calling',icon:MoreHorizontal},
 {id:'websocket',name:'اتصال زنده',desc:'بررسی دسترس‌پذیری ارتباط بلادرنگ',icon:RefreshCcw},
]
const labels=Object.fromEntries(MODES.map(m=>[m.id,m.name]))
const EFFORTS=[{id:'instant',title:'Instant',desc:'حالت پیش‌فرض مدل'},{id:'low',title:'Low',desc:'تفکر سبک'},{id:'medium',title:'Medium',desc:'تفکر متعادل'},{id:'high',title:'High',desc:'تفکر عمیق'},{id:'xhigh',title:'Extra High',desc:'در صورت پشتیبانی مدل'}]
const defaults={selectedModel:'auto',reasoningEffort:'instant',selectedAccount:'demo',theme:'dark',language:'fa',voice:'marin',speechModel:'gpt-4o-mini-tts',autoSpeak:false}
const time=()=>Date.now()
const mk=(kind,contents={})=>({id:Math.random().toString(36).slice(2),kind,at:time(),...contents})
const errText=e=>e?.message||'درخواست انجام نشد.'
const parseResponse=v=>{
 if(typeof v==='string')return v
 if(v?.output_text)return v.output_text
 if(v?.output){return v.output.flatMap(x=>(x.content||[]).map(c=>c.text||'').filter(Boolean)).join('\n')||JSON.stringify(v.output,null,2)}
 if(v?.choices?.[0]?.message){const m=v.choices[0].message;return m.content||JSON.stringify(m.tool_calls||m,null,2)}
 return JSON.stringify(v,null,2)
}
function BrandMark({small=false}){return <div className={'brand-mark '+(small?'mini':'')}><div className="mark-planet"/><div className="mark-orbit"/><div className="mark-star">✦</div></div>}
function Login({session,onLogin,loading,setLoading,showToast}){
 const [phone,setPhone]=useState(''),[code,setCode]=useState(''),[step,setStep]=useState(session?.pending?'code':'phone')
 useEffect(()=>{if(session?.pending){setPhone(session.pending);setStep('code')}},[session?.pending])
 const send=async e=>{e.preventDefault();try{setLoading(true);if(step==='phone'){await call('/auth/phone',{method:'POST',body:{phone}});setStep('code');showToast('شماره ثبت شد. کد آزمایشی ۱۲۳۴۵ است.')}else{const v=await call('/auth/verify',{method:'POST',body:{code}});setCsrf(v.csrf);await onLogin(v)}}catch(e){showToast(errText(e),'error')}finally{setLoading(false)}}
 return <div className="login-screen" dir="rtl"><div className="login-orb orb-one"/><div className="login-orb orb-two"/><section className="login-pane"><BrandMark/><div className="login-eyebrow">CHATGPTCLONE · INTELLIGENT WORKSPACE</div><h1>خوش آمدی به chatgptclone</h1><p className="login-copy">یک فضای آرام برای گفت‌وگو، تصویر، صدا و خلاقیت. همه چیز در یک جا.</p><form onSubmit={send} className="login-form">{step==='phone'?<><label htmlFor="login-phone">شماره موبایل</label><Input id="login-phone" value={phone} onChange={e=>setPhone(e.target.value)} inputMode="tel" autoComplete="tel" dir="ltr" placeholder="09123456789" required/><Button type="submit" disabled={loading}>{loading?'در حال بررسی...':'ادامه با شماره موبایل'} <ChevronLeft size={17}/></Button></>:<><label htmlFor="login-code">کد تأیید</label><div className="phone-subtitle">شماره {phone}</div><Input id="login-code" value={code} onChange={e=>setCode(e.target.value)} inputMode="numeric" autoComplete="one-time-code" dir="ltr" placeholder="12345" maxLength={5} required/><Button type="submit" disabled={loading}>{loading?'در حال ورود...':'تأیید و ورود'} <ChevronLeft size={17}/></Button><button className="text-action" type="button" onClick={async()=>{await call('/auth/reset',{method:'POST'}).catch(()=>{});setCode('');setStep('phone')}}>تغییر شماره موبایل</button></>}</form><p className="login-note">ورود آزمایشی با کد ثابت <b>12345</b> · بدون ارسال پیامک</p></section><aside className="login-art"><div className="login-glow"/><div className="art-window"><span className="art-caption"><Sparkles size={16}/> فضای خلاقیت</span><div className="art-title">ایده‌هایت را<br/>به واقعیت تبدیل کن.</div><div className="art-bubbles"><span>گفت‌وگو</span><span>تصویر</span><span>صدا</span></div></div></aside></div>
}
function MediaCard({item,onEdit}){
 const [url,setUrl]=useState(item.url||'')
 useEffect(()=>{let revoked=false,local='';if(item.mediaId){getMedia(item.mediaId).then(b=>{if(b&&!revoked){local=URL.createObjectURL(b);setUrl(local)}}).catch(()=>{})}return()=>{revoked=true;if(local)URL.revokeObjectURL(local)}},[item.mediaId])
 async function save(){try{if(item.mediaId){const b=await getMedia(item.mediaId);if(b){downloadBlob(b,item.fileName||'chatgptclone-output');return}}if(url){const a=document.createElement('a');a.href=url;a.download=item.fileName||'chatgptclone-output';a.target='_blank';a.rel='noopener';a.click()}}catch{}}
 if(item.kind==='image')return <div className="media-image"><div className="media-image-area">{url?<img src={url} alt={item.title||'تصویر ساخته‌شده'}/>:<div className="media-missing">تصویر در این دستگاه در دسترس نیست</div>}</div><div className="media-tools"><span>{item.title||'تصویر ساخته‌شده'}</span><div><button title="ویرایش این تصویر" onClick={()=>onEdit(item,url)}><WandSparkles size={17}/> ویرایش</button><button title="دریافت تصویر" onClick={save}><Download size={17}/></button></div></div></div>
 if(item.kind==='audio')return <div className="media-audio"><div className="media-audio-icon"><AudioLines size={22}/></div><div><b>{item.title||'فایل صوتی'}</b>{url?<audio src={url} controls preload="none"/>:<small>فایل صوتی در این مرورگر در دسترس نیست</small>}</div><button title="دریافت فایل صوتی" onClick={save}><Download size={18}/></button></div>
 if(item.kind==='file')return <div className="media-file"><FileText size={22}/><div><b>{item.title}</b><small dir="ltr">{item.fileId||'فایل محلی'}</small></div></div>
 return null
}
function Message({item,onEdit,onReuse}){
 const mine=item.role==='user'
 return <article className={'message-row '+(mine?'mine':'assistant')}><div className={'message-avatar '+(mine?'is-user':'is-brand')}>{mine?'ش':<BrandMark small/>}</div><div className="message-content"><div className="message-meta">{mine?'شما':'chatgptclone'}{item.mode&&item.mode!=='chat'&&<span className="mode-tag">{labels[item.mode]||item.mode}</span>}</div>{item.text&&<div className="message-text" dir="auto">{item.text}</div>}{item.kind==='image'||item.kind==='audio'||item.kind==='file'?<MediaCard item={item} onEdit={onEdit}/>:null}{!mine&&item.text&&<button className="message-copy" title="استفاده مجدد از متن" onClick={()=>onReuse(item.text)}><Copy size={14}/></button>}</div></article>
}
function ChatActions({chat,action}){
 return <Dropdown><DropdownTrigger asChild><button type="button" className="chat-actions-trigger" title="گزینه‌های گفتگو" aria-label={`گزینه‌های ${chat.title}`} onClick={e=>e.stopPropagation()}><MoreHorizontal size={17}/></button></DropdownTrigger><DropdownContent dir="rtl" align="start" className="conversation-actions">
 <DropdownItem onSelect={()=>action(chat,'pinned')}><Pin size={16}/> {chat.pinned?'برداشتن سنجاق':'سنجاق کردن'}</DropdownItem>
 <DropdownItem onSelect={()=>action(chat,'rename')}><Pencil size={16}/> تغییر نام</DropdownItem>
 <DropdownItem onSelect={()=>action(chat,'share')}><Share2 size={16}/> کپی لینک خصوصی</DropdownItem>
 <DropdownItem onSelect={()=>action(chat,'locked')}><Lock size={16}/> {chat.locked?'باز کردن قفل':'قفل کردن'}</DropdownItem>
 <DropdownItem onSelect={()=>action(chat,'archived')}><Archive size={16}/> {chat.archived?'بازگردانی از بایگانی':'بایگانی'}</DropdownItem>
 <DropdownSeparator/>
 <DropdownItem className="chat-delete-action" onSelect={()=>action(chat,'delete')}><Trash2 size={16}/> حذف گفتگو</DropdownItem>
 </DropdownContent></Dropdown>
}
function Composer({mode,setMode,value,setValue,send,busy,stop,attachment,setAttachment,openPick,mask,clearMask,recording,record,dictating,toggleDictation,toggleMenu,menuOpen,selectedAccount,model,setModel,preferences,accountReady,mentionItems,selectedModel,modelOptions,onModelSelect,reasoningEffort,onEffortSelect,chatLocked}){
 const input=useRef(null),[mentionOpen,setMentionOpen]=useState(false),[mentionQuery,setMentionQuery]=useState('')
 useEffect(()=>{input.current?.focus()},[mode])
 const active=MODES.find(m=>m.id===mode)||MODES[0]
 const needsFile=['edit','variation','transcriptions','files'].includes(mode)
 const noPrompt=['transcriptions','files','variation'].includes(mode)
 const canSend=!busy && !chatLocked && (mode==='websocket'||(noPrompt?Boolean(attachment):(value.trim()|| (mode==='edit'&&attachment))))
 function handleChange(e){const str=e.target.value;setValue(str);const match=str.match(/(?:^|\s)@([^\s@]*)$/);setMentionOpen(Boolean(match));setMentionQuery(match?.[1]||'')}
 function useMention(item){setValue(v=>v.replace(/(?:^|\s)@([^\s@]*)$/,s=>s.startsWith(' ')?` @${item.name} `:`@${item.name} `));setMentionOpen(false);input.current?.focus()}
 return <div className="composer-holder"><div className="composer-shell"><div className="composer-top"><div className="chat-engine-controls"><label><Sparkles size={14}/> مدل</label><select aria-label="انتخاب مدل گفت‌وگو" value={selectedModel} onChange={e=>onModelSelect(e.target.value)}>{modelOptions.map(m=><option key={m.id} value={m.id}>{m.id}</option>)}</select><label className="effort-caption">سطح تفکر</label><input aria-label="سطح تفکر" type="range" min="0" max="4" step="1" value={Math.max(0,EFFORTS.findIndex(x=>x.id===reasoningEffort))} onChange={e=>onEffortSelect(EFFORTS[Number(e.target.value)].id)}/><span className="effort-value" title="این تنظیم تنها در مدل‌هایی تأثیر دارد که reasoning_effort را بپذیرند">{EFFORTS.find(x=>x.id===reasoningEffort)?.title||'Instant'}</span></div>{chatLocked&&<div className="locked-note"><Lock size={14}/> این گفتگو قفل شده است؛ برای ادامه قفل را از منوی سه‌نقطه‌ای بردار.</div>}{mode!=='chat' &&<div className="tool-selected"><active.icon size={16}/><span>{active.name}</span><button aria-label="بازگشت به چت" onClick={()=>{setMode('chat');clearMask()}}><X size={14}/></button></div>}{(mode==='image'||mode==='edit'||mode==='variation')&&<div className="inline-options"><label>مدل تصویر</label><select value={model} onChange={e=>setModel(e.target.value)}><option value="gpt-image-2">gpt-image-2</option><option value="gpt-image-1">gpt-image-1</option></select><span className="option-note">ابعاد ۱۰۲۴×۱۰۲۴</span></div>}{mode==='speech'&&<div className="inline-options"><label>زبان: فارسی</label><span className="option-note">صدا: {preferences.voice}</span><span className="option-note">مدل: {preferences.speechModel}</span></div>}{mode==='transcriptions'&&<div className="inline-options"><label>زبان خروجی</label><span className="option-note">{preferences.language==='fa'?'فارسی':preferences.language==='auto'?'خودکار':preferences.language}</span></div>}{mode==='tools'&&<span className="option-note">تابع نمونهٔ ابزار فقط برای درخواست مدل است؛ اجرا به تأیید شما نیاز دارد.</span>}{attachment&&<div className="attach-chip"><Paperclip size={15}/><span title={attachment.name}>{attachment.name}</span><button title="برداشتن پیوست" onClick={()=>{setAttachment(null);clearMask()}}><X size={13}/></button></div>}{mask&&<div className="attach-chip"><WandSparkles size={14}/> ماسک ویرایش اضافه شد <button onClick={clearMask}><X size={13}/></button></div>}</div>
 <div className="composer-writing">{mentionOpen&&<div className="mention-menu"><div className="mention-title">افزودن به متن</div>{mentionItems.filter(x=>x.name.includes(mentionQuery)).slice(0,6).map(x=><button key={x.id} onClick={()=>useMention(x)}><FileText size={14}/> {x.name}</button>)}{!mentionItems.length&&<p>فایلی برای اشاره وجود ندارد.</p>}</div>}<Textarea ref={input} value={value} onChange={handleChange} onKeyDown={e=>{if(e.key==='Escape')setMentionOpen(false);if(e.key==='Enter'&&!e.shiftKey&&!e.nativeEvent.isComposing){e.preventDefault();if(mentionOpen)setMentionOpen(false);else if(canSend)send()}}} placeholder={mode==='image'?'چه تصویری بسازم؟ جزئیات را توصیف کن...':mode==='edit'?'کدام قسمت تصویر چگونه تغییر کند؟':mode==='speech'?'متنی که می‌خواهی با صدای طبیعی فارسی خوانده شود...':mode==='transcriptions'?'یک فایل صوتی انتخاب کن یا با میکروفون ضبط کن...':mode==='files'?'یک فایل از دستگاه انتخاب کن...':mode==='variation'?'عکس مرجع را انتخاب کن...':'پیامت را بنویس یا با @ به فایل اشاره کن...'} rows={2}/></div>
 <div className="composer-bottom"><div className="composer-actions"><Dropdown open={menuOpen} onOpenChange={toggleMenu}><DropdownTrigger asChild><button className="plus-btn" aria-label="افزودن ابزار"><Plus size={21}/></button></DropdownTrigger><DropdownContent className="tool-menu" dir="rtl">{MODES.map(m=><DropdownItem key={m.id} onSelect={()=>{if(['edit','variation','transcriptions','files'].includes(m.id))openPick(m.id);else if(m.id==='voice'){setMode('voice');record('voice')}else setMode(m.id)}}><span className="tool-icon"><m.icon size={18}/></span><span><b>{m.name}</b><small>{m.desc}</small></span></DropdownItem>)}</DropdownContent></Dropdown><button className="icon-btn" title="افزودن فایل" onClick={()=>openPick('files')}><Paperclip size={19}/></button><button className={'icon-btn '+(dictating?'record-active':'')} title={dictating?'پایان دیکته':'دیکته صوتی؛ تبدیل مستقیم به متن پرامپت'} onClick={toggleDictation}>{dictating?<Square size={18}/>:<Mic size={19}/>}</button></div><div className="compose-rail"><span className="compose-model"><Sparkles size={13}/> {selectedAccount||'حساب نمونه'}</span>{busy?<button className="submit-btn active" onClick={stop} aria-label="توقف"><Square size={15}/></button>:<button className="submit-btn" disabled={!canSend} onClick={send} aria-label="ارسال پیام"><ArrowUp size={21}/></button>}</div></div></div><div className="composer-footnote">Shift + Enter برای خط جدید · {accountReady?'اتصال فعال':'حساب نمایشی — امکانات چندرسانه‌ای به حساب متصل نیاز دارند'}</div></div>
}
function App(){
 const [session,setSession]=useState(null),[busyLogin,setBusyLogin]=useState(false),[booting,setBooting]=useState(true)
 const [state,setState]=useState(null),[prefs,setPrefs]=useState(defaults),[chatId,setChatId]=useState(null),[messages,setMessages]=useState([])
 const [prompt,setPrompt]=useState(''),[mode,setMode]=useState('chat'),[model,setModel]=useState('gpt-image-2'),[file,setFile]=useState(null),[mask,setMask]=useState(null)
 const [menuOpen,setMenuOpen]=useState(false),[sidebar,setSidebar]=useState(false),[settings,setSettings]=useState(false),[annotation,setAnnotation]=useState(null)
 const [busy,setBusy]=useState(false),[recording,setRecording]=useState(false),[dictating,setDictating]=useState(false),[archivedView,setArchivedView]=useState(false),[modelOptions,setModelOptions]=useState([{id:'auto'}]),[toast,setToast]=useState(null),[mediaList,setMediaList]=useState([])
 const voiceOnce=useRef(false),deepLinkHandled=useRef(false),dictationRecorder=useRef(null),dictationChunks=useRef([]),fileInput=useRef(null),pickMode=useRef('files'),abortRef=useRef(null),recorderRef=useRef(null),chunksRef=useRef([]),bottomRef=useRef(null),chatScroll=useRef(null),mainRef=useRef(null),toastTimer=useRef(null)
 const accounts=state?.accounts||[],accountId=prefs.selectedAccount||'demo',account=accounts.find(a=>a.id===accountId)||accounts[0],connected=Boolean(account&&!account.demo)
 const activeChat=state?.chats?.find(c=>c.id===chatId),timelineKey=chatId||'draft'
 const mentionItems=useMemo(()=>mediaList.map(m=>({id:m.fileId||m.id,name:m.title||'فایل'})).filter(Boolean),[mediaList])
 const showToast=useCallback((message,type='success')=>{setToast({message,type});clearTimeout(toastTimer.current);toastTimer.current=setTimeout(()=>setToast(null),5500)},[])
 useEffect(()=>{let alive=true;call('/session').then(v=>{if(!alive)return;setSession(v);setCsrf(v.csrf);if(v.signedIn) return call('/panel/state').then(data=>{if(alive){setState(data);setPrefs({...defaults,...data.preferences})}})}).catch(()=>showToast('دسترسی به chatgptclone امکان‌پذیر نیست.','error')).finally(()=>{if(alive)setBooting(false)});return()=>{alive=false;clearTimeout(toastTimer.current)}},[showToast])
 useEffect(()=>{document.documentElement.dataset.theme=prefs.theme;document.documentElement.dir='rtl';document.documentElement.lang='fa'},[prefs.theme])
 useEffect(()=>{if(booting||!session?.signedIn||!mainRef.current)return;const ctx=gsap.context(()=>{gsap.fromTo('.side-inner > *',{opacity:0,x:20},{opacity:1,x:0,duration:.5,stagger:.055,ease:'power2.out'});gsap.fromTo('.chat-main-header',{opacity:0,y:-15},{opacity:1,y:0,duration:.5,ease:'power2.out'})},mainRef);return()=>ctx.revert()},[booting,session?.signedIn])
 useEffect(()=>{const el=document.querySelector('.welcome-glow');if(el){try{const a=animate(el,{scale:[.97,1.05,.97],opacity:[.55,.9,.55],duration:8000,loop:true,ease:'inOutSine'});return()=>a?.pause?.()}catch{}}},[chatId,session?.signedIn])
 useEffect(()=>{bottomRef.current?.scrollIntoView({behavior:window.matchMedia('(prefers-reduced-motion: reduce)').matches?'auto':'smooth',block:'end'})},[messages,busy])
 async function refresh(){const data=await call('/panel/state');setState(data);setPrefs({...defaults,...data.preferences});return data}
 async function onLogin(s){setSession(s);setCsrf(s.csrf);const d=await refresh();setChatId(null);setMessages([]);showToast('به chatgptclone خوش آمدی')}
 async function updateTheme(){const theme=prefs.theme==='dark'?'light':'dark';try{const p=await call('/panel/preferences',{method:'POST',body:{...prefs,theme}});setPrefs(p)}catch(e){showToast(errText(e),'error')}}
 useEffect(()=>{
  if(!session?.signedIn||!state?.chats||deepLinkHandled.current)return
  deepLinkHandled.current=true
  const requested=new URLSearchParams(location.search).get('chat')
  if(requested&&state.chats.some(c=>c.id===requested))openChat(requested)
 },[session?.signedIn,state?.chats])
 async function updateChatPref(patch){
  const next={...prefs,...patch};try{const saved=await call('/panel/preferences',{method:'POST',body:next});setPrefs({...defaults,...saved})}catch(e){showToast(errText(e),'error')}
 }
 useEffect(()=>{if(!session?.signedIn||!accountId)return;let active=true;
  call(`/panel/accounts/${encodeURIComponent(accountId)}/models`).then(r=>{if(active)setModelOptions([{id:'auto'},...(r?.data||[]).filter(v=>v?.id&&v.id!=='auto')])}).catch(()=>{if(active)setModelOptions([{id:'auto'}])});
  return()=>{active=false}
 },[session?.signedIn,accountId])
 async function chatAction(chat,type){
  try{
   if(type==='share'){
     const privateLink=window.location.origin+window.location.pathname+'?chat='+encodeURIComponent(chat.id)
     await navigator.clipboard.writeText(privateLink);showToast('پیوند خصوصی کپی شد؛ فقط کاربر واردشده به گفتگو دسترسی دارد.');return
   }
   if(type==='rename'){
     const title=window.prompt('نام جدید گفتگو',chat.title);if(!title?.trim())return
     await call(`/panel/chats/${chat.id}`,{method:'PATCH',body:{title:title.trim()}})
   }else if(type==='delete'){
     if(!window.confirm(`گفتگوی «${chat.title}» حذف شود؟`))return
     await call(`/panel/chats/${chat.id}`,{method:'DELETE'})
     saveTimeline(session.phone,chat.id,[])
     if(chatId===chat.id)newChat()
   }else if(['pinned','archived','locked'].includes(type)){
     await call(`/panel/chats/${chat.id}`,{method:'PATCH',body:{[type]:!chat[type]}})
   }
   const d=await call('/panel/state');setState(d)
   if(type==='archived'&&chat.id===chatId&&!chat.archived)newChat()
   if(type==='locked'&&chat.id===chatId)showToast(chat.locked?'قفل برداشته شد':'گفتگو قفل شد')
  }catch(e){showToast(errText(e),'error')}
 }
 async function logout(){try{await call('/auth/logout',{method:'POST'});setCsrf('');setSession({signedIn:false,pending:null});setState(null);setMessages([]);setChatId(null)}catch(e){showToast(errText(e),'error')}}
 function newChat(){setChatId(null);setMessages([]);setPrompt('');setMode('chat');setFile(null);setMask(null);setMediaList([]);setSidebar(false)}
 async function openChat(id){try{
 const data=await call('/panel/chats/'+id);setChatId(id)
 const items=(data.messages||[]).map((m,index)=>mk('text',{role:m.role,text:m.content,mode:'chat',createdAt:m.createdAt||index}))
 const events=(data.events||[]).map(e=>({...e,id:'event-'+e.eventId,at:e.createdAt||Date.now()}))
 const local=events.length?[]:getTimeline(session.phone,id).map(m=>({...m,role:m.role||'assistant',createdAt:m.at||Date.now()}))
 const all=[...items,...events,...local].sort((a,b)=>(a.createdAt||a.at||0)-(b.createdAt||b.at||0))
 setMessages(all);setMediaList(all.filter(x=>x.kind==='file'));setSidebar(false)
 }catch(e){showToast(errText(e),'error')}}
 async function ensureChat(){if(chatId)return chatId;const created=await call('/panel/chats',{method:'POST',body:{account:accountId,title:prompt.slice(0,70)||'گفت‌وگوی چندرسانه‌ای'}});setChatId(created.id);setState(old=>({...old,chats:[created,...(old?.chats||[])]}));return created.id}
 function persistMedia(id,item){const prev=getTimeline(session.phone,id);saveTimeline(session.phone,id,[...prev,item]);}
 async function addItem(item,id){setMessages(arr=>[...arr,item]);if(id){
  await call(`/panel/chats/${id}/events`,{method:'POST',body:item}).catch(e=>showToast('ذخیره رویداد انجام نشد: '+errText(e),'error'))
  persistMedia(id,item)
 }}
 async function sendChat(text,voice=false,forcedChatId=null){let accumulated='',newId=chatId,hadError='';const controller=new AbortController();abortRef.current=controller;await streamChat({chat_id:forcedChatId||chatId||undefined,account:accountId,file_ids:mediaList.filter(m=>m.fileId && text.includes('@'+(m.title||''))).map(m=>m.fileId).slice(0,8),model:prefs.selectedModel||'auto',...(prefs.reasoningEffort&&prefs.reasoningEffort!=='instant'?{reasoning_effort:prefs.reasoningEffort}:{}),message:text},e=>{if(e.type==='chat'){newId=e.chat.id;setChatId(e.chat.id);setState(old=>({...old,chats:[e.chat,...(old?.chats||[]).filter(c=>c.id!==e.chat.id)]}))}else if(e.type==='delta'){accumulated+=e.text||'';setMessages(arr=>{const exists=arr.findIndex(x=>x.id==='live-response');if(exists!==-1)return arr.map(x=>x.id==='live-response'?{...x,text:accumulated}:x);return [...arr,{id:'live-response',kind:'text',role:'assistant',text:accumulated,mode:'chat'}]})}else if(e.type==='done'){accumulated=e.result?.message||accumulated}else if(e.type==='error'){hadError=e.message||'خطا در پاسخ'}},controller.signal);if(hadError)throw new Error(hadError);setMessages(arr=>{const exists=arr.some(x=>x.id==='live-response');return exists?arr.map(x=>x.id==='live-response'?{...x,id:Math.random().toString(36),text:accumulated}:x):[...arr,mk('text',{role:'assistant',text:accumulated,mode:'chat'})]});if(voice&&accumulated)await speak(accumulated,newId,true);else if(prefs.autoSpeak&&accumulated&&connected)await speak(accumulated,newId,true);return newId}
 async function speak(text,id,fromChat=false){const payload={model:prefs.speechModel,voice:prefs.voice,input:text,response_format:'mp3'};if(prefs.speechModel==='gpt-4o-mini-tts')payload.instructions='Speak in natural Iranian Persian (fa-IR), with native Persian rhythm, vowels, and a warm conversational tone. Avoid English pronunciation.';const blob=await call(`/panel/tools/${accountId}/speech`,{method:'POST',body:payload});if(!(blob instanceof Blob))throw new Error('سرویس خروجی صوتی معتبر برنگرداند.');const mediaId=await putMedia(blob);const item=mk('audio',{role:'assistant',title:fromChat?'پاسخ صوتی':'صدای ساخته‌شده',mediaId,fileName:'chatgptclone-voice.mp3',mode:'speech'});await addItem(item,id);if(fromChat){const u=URL.createObjectURL(blob);const audio=new Audio(u);audio.play().catch(()=>{});audio.onended=()=>URL.revokeObjectURL(u)}}
 async function useImages(result,id,title){const images=await imageResults(result);if(!images.length)throw new Error('تصویری در پاسخ سرویس پیدا نشد.');for(const image of images){const mediaId=image.blob?await putMedia(image.blob):null;await addItem(mk('image',{role:'assistant',title,mediaId,url:image.blob?'':image.url,fileName:'chatgptclone-image.png',mode}),id)}}
 async function send(){if(busy)return;const text=prompt.trim();const currentMode=mode;const needsFile=['edit','variation','transcriptions','files'].includes(currentMode);if(needsFile&&!file){showToast('ابتدا فایل موردنیاز را انتخاب کن.','error');return}if(!text&&!needsFile&&currentMode!=='websocket'){return}setBusy(true);abortRef.current=new AbortController();try{if(activeChat?.locked){showToast('گفتگو قفل شده است.','error');return}if(currentMode==='chat'||currentMode==='voice'){setMessages(v=>[...v,mk('text',{role:'user',text,mode})]);setPrompt('');await sendChat(text,currentMode==='voice');return}const id=await ensureChat();await addItem(mk('text',{role:'user',text:text||file?.name||'درخواست',mode:currentMode}),id);setPrompt('');if(currentMode==='image'){await useImages(await call(`/panel/tools/${accountId}/image`,{method:'POST',body:{model,prompt:text,size:'1024x1024',n:1,response_format:'b64_json'}}),id,'تصویر ساخته‌شده')}
 else if(['edit','variation'].includes(currentMode)){const body=new FormData();body.append('model',model);body.append('n','1');body.append('response_format','b64_json');body.append('image',file,file.name||'source.png');if(currentMode==='edit'){body.append('prompt',text);if(mask)body.append('mask',mask,mask.name||'mask.png')}await useImages(await call(`/panel/tools/${accountId}/${currentMode}`,{method:'POST',body,form:true}),id,currentMode==='edit'?'تصویر ویرایش‌شده':'تنوع تصویر')}
 else if(currentMode==='speech'){await speak(text,id)}
 else if(currentMode==='transcriptions'){const mediaId=await putMedia(file);await addItem(mk('audio',{role:'user',title:file.name||'فایل صوتی',mediaId,fileName:file.name||'uploaded-audio.webm',mode:'transcriptions'}),id);const body=new FormData();body.append('model','whisper-1');body.append('language',prefs.language==='auto'?'fa':prefs.language);body.append('response_format','json');if(text)body.append('prompt',text.slice(0,1000));body.append('file',file,file.name||'voice.webm');const result=await call(`/panel/tools/${accountId}/transcriptions`,{method:'POST',body,form:true});const transcription=result?.text||parseResponse(result);await addItem(mk('text',{role:'assistant',text:transcription,mode:'transcriptions'}),id);setPrompt(transcription);showToast('متن صدا در کادر پیام قرار گرفت')}
 else if(currentMode==='files'){const body=new FormData();body.append('purpose','assistants');body.append('file',file,file.name);const result=await call(`/panel/tools/${accountId}/files`,{method:'POST',body,form:true});const it=mk('file',{role:'assistant',title:file.name,fileId:result?.id,mode});await addItem(it,id);setMediaList(v=>[...v,it]);showToast('فایل بارگذاری شد. می‌توانی با @ به آن اشاره کنی.')}
 else if(currentMode==='responses'){const result=await call(`/panel/tools/${accountId}/responses`,{method:'POST',body:{model:prefs.selectedModel||'auto',input:text,stream:false,...(prefs.reasoningEffort!=='instant'?{reasoning:{effort:prefs.reasoningEffort}}:{})}});await addItem(mk('text',{role:'assistant',text:parseResponse(result),mode:currentMode}),id)}
 else if(currentMode==='websocket'){const result=await call(`/panel/tools/${accountId}/websocket`,{method:'POST',body:{}});await addItem(mk('text',{role:'assistant',text:parseResponse(result),mode:'websocket'}),id)}
 else if(currentMode==='tools'){const tool={type:'function',function:{name:'get_current_date',description:'Get the current date from a caller tool',parameters:{type:'object',properties:{timezone:{type:'string'}},required:[]}}};const result=await call(`/panel/tools/${accountId}/chat`,{method:'POST',body:{model:prefs.selectedModel||'auto',stream:false,messages:[{role:'user',content:text}],tools:[tool],tool_choice:'auto',...(prefs.reasoningEffort!=='instant'?{reasoning_effort:prefs.reasoningEffort}:{})}});await addItem(mk('text',{role:'assistant',text:parseResponse(result),mode:currentMode}),id)}
 setFile(null);setMask(null);setMode('chat')
 }catch(e){if(e.name!=='AbortError')showToast(errText(e),'error')}finally{setBusy(false);abortRef.current=null}}
 function stop(){abortRef.current?.abort();setBusy(false);setMessages(arr=>arr.map(m=>m.id==='live-response'?{...m,id:Math.random().toString(36)}:m))}
 function selectFile(next){pickMode.current=next;setMode(next);fileInput.current?.click()}
 function receiveFile(f){if(!f)return;setFile(f);setMask(null);showToast('فایل به کادر پیام افزوده شد')}
 async function editImage(item,url){try{let blob=item.mediaId?await getMedia(item.mediaId):null;if(!blob&&url){const resp=await fetch(url);blob=await resp.blob()}if(!blob)throw new Error('برای ویرایش این تصویر، فایل اصلی را از دستگاه انتخاب کن.');setFile(new File([blob],'original.png',{type:blob.type||'image/png'}));const u=URL.createObjectURL(blob);setAnnotation({item,url:u})}catch(e){showToast(errText(e),'error');selectFile('edit')}}
 function applyMask(f){setMask(f);setMode('edit');if(annotation?.url?.startsWith('blob:'))URL.revokeObjectURL(annotation.url);setAnnotation(null);showToast('ناحیه علامت‌گذاری شد؛ توضیح ویرایش را بنویس.')}
 async function toggleDictation(){
  if(dictating){dictationRecorder.current?.stop();setDictating(false);return}
  if(busy){showToast('ابتدا درخواست جاری را تمام کن.','error');return}
  try{
   const stream=await navigator.mediaDevices.getUserMedia({audio:true})
   const opts=MediaRecorder.isTypeSupported('audio/webm;codecs=opus')?{mimeType:'audio/webm;codecs=opus'}:{}
   const recorder=new MediaRecorder(stream,opts);dictationRecorder.current=recorder;dictationChunks.current=[]
   recorder.ondataavailable=e=>{if(e.data.size)dictationChunks.current.push(e.data)}
   recorder.onstop=()=>{
    stream.getTracks().forEach(t=>t.stop());setDictating(false)
    const blob=new Blob(dictationChunks.current,{type:recorder.mimeType||'audio/webm'});
    if(!blob.size)return
    const audio=new File([blob],'dictation.webm',{type:blob.type})
    ;(async()=>{setBusy(true);try{
      const body=new FormData();body.append('file',audio,audio.name);body.append('model','whisper-1');body.append('response_format','json')
      if(prefs.language!=='auto')body.append('language',prefs.language)
      const result=await call(`/panel/tools/${accountId}/transcriptions`,{method:'POST',body,form:true})
      const text=typeof result==='string'?result:result?.text
      if(!text?.trim())throw new Error('متن قابل تشخیصی در صدا پیدا نشد.')
      setPrompt(old=>(old.trim()?old.trimEnd()+' ':'')+text.trim())
      setMode('chat');showToast('متن دیکته به کادر پیام افزوده شد؛ فایل صوتی ذخیره نشد.')
    }catch(e){showToast(errText(e),'error')}finally{setBusy(false)}})()
   }
   recorder.start();setDictating(true);showToast('دیکته آغاز شد؛ برای تبدیل به متن دوباره روی میکروفون بزن.')
  }catch(e){showToast('دسترسی میکروفون و اتصال HTTPS لازم است.','error')}
 }
 async function record(asMode){if(recording){recorderRef.current?.stop();setRecording(false);return}try{voiceOnce.current=asMode==='voice'||mode==='voice';const stream=await navigator.mediaDevices.getUserMedia({audio:true});const recorder=new MediaRecorder(stream);recorderRef.current=recorder;chunksRef.current=[];recorder.ondataavailable=e=>{if(e.data.size)chunksRef.current.push(e.data)};recorder.onstop=()=>{stream.getTracks().forEach(x=>x.stop());const blob=new Blob(chunksRef.current,{type:recorder.mimeType||'audio/webm'});const audioFile=new File([blob],'recording.webm',{type:blob.type});setFile(audioFile);(async()=>{try{const id=await ensureChat();const mediaId=await putMedia(blob);await addItem(mk('audio',{role:'user',title:'ضبط صدای شما',fileName:'chatgptclone-recording.webm',mediaId,mode:'transcriptions'}),id);if(voiceOnce.current){voiceOnce.current=false;setBusy(true);const body=new FormData();body.append('model','whisper-1');body.append('language',prefs.language==='auto'?'fa':prefs.language);body.append('response_format','json');body.append('file',audioFile,audioFile.name);const result=await call(`/panel/tools/${accountId}/transcriptions`,{method:'POST',body,form:true});const transcription=result?.text||parseResponse(result);setMessages(v=>[...v,mk('text',{role:'user',text:transcription,mode:'voice'})]);await sendChat(transcription,true,id);setMode('chat');setFile(null)}else{setMode('transcriptions');showToast('صدای ضبط‌شده را می‌توانی دانلود یا به متن تبدیل کنی.')}}catch(e){showToast(errText(e),'error')}finally{setBusy(false)}})()};recorder.start();setRecording(true);showToast('ضبط شروع شد؛ برای پایان، دوباره میکروفون را لمس کن.')}catch{showToast('برای ضبط صدا، دسترسی میکروفون و HTTPS لازم است.','error')}}
 const theme=prefs.theme==='dark';
 if(booting)return <div className="boot"><BrandMark/><span>chatgptclone در حال آماده‌سازی است...</span></div>
 if(!session?.signedIn)return <Login session={session} onLogin={onLogin} loading={busyLogin} setLoading={setBusyLogin} showToast={showToast}/>
 return <div className={'app-layout '+(theme?'dark-ui':'light-ui')} ref={mainRef} dir="rtl"><div className={'mobile-overlay '+(sidebar?'open':'')} onClick={()=>setSidebar(false)}/><aside className={'app-sidebar '+(sidebar?'expanded':'')}><div className="side-inner"><div className="brand"><BrandMark small/><span>chatgptclone</span><button className="collapse-btn" onClick={()=>setSidebar(false)} title="بستن منو"><Menu size={18}/></button></div><Button className="new-chat" variant="outline" onClick={newChat}><Plus size={19}/> گفت‌وگوی جدید <span>⌘ K</span></Button><div className="side-section-title"><span>{archivedView?'گفتگوهای بایگانی‌شده':'گفتگوهای شما'}</span><button className="side-archive-toggle" onClick={()=>setArchivedView(v=>!v)} title="نمایش یا خروج از بایگانی">{archivedView?<ArchiveRestore size={16}/>:<Archive size={16}/>}</button></div><nav className="chat-nav">{(state?.chats||[]).filter(c=>Boolean(c.archived)===archivedView).length===0&&<div className="empty-nav">{archivedView?'گفتگوی بایگانی‌شده‌ای نیست':'هنوز گفت‌وگویی ندارید'}</div>}{(state?.chats||[]).filter(c=>Boolean(c.archived)===archivedView).sort((a,b)=>Number(b.pinned)-Number(a.pinned)).map(c=><div key={c.id} className={'chat-nav-row '+(chatId===c.id?'selected':'')}><button onClick={()=>openChat(c.id)} className="chat-link" title={c.title}><MessageCircle size={16}/><span>{c.title}</span>{c.pinned&&<Pin size={12}/>}{c.locked&&<Lock size={12}/>}</button><ChatActions chat={c} action={chatAction}/></div>)}</nav><div className="sidebar-bottom"><button className="sidebar-setting" onClick={()=>setSettings(true)}><Settings2 size={18}/> تنظیمات</button><button className="sidebar-setting" onClick={updateTheme}>{theme?<Sun size={18}/>:<Moon size={18}/>} ظاهر {theme?'روشن':'تیره'}</button><div className="user-card"><div className="user-avatar">{session.phone?.slice(-2)}</div><div className="user-meta"><b>کاربر chatgptclone</b><span dir="ltr">{session.phone}</span></div><button title="خروج از حساب" onClick={logout}><X size={18}/></button></div></div></div></aside><main className="chat-main"><header className="chat-main-header"><div className="header-leading"><button className="mobile-menu" onClick={()=>setSidebar(true)} title="باز کردن منو"><Menu size={20}/></button><span className="head-title">{activeChat?.title||'chatgptclone'}</span><ChevronDown size={16}/><Badge tone={connected?'success':'muted'}>{connected?'متصل':'نمایشی'}</Badge></div><div className="header-actions"><span className="header-account">{account?.label||'حساب نمونه'}</span><button title="تغییر ظاهر" onClick={updateTheme}>{theme?<Sun size={19}/>:<Moon size={19}/>}</button><button title="تنظیمات" onClick={()=>setSettings(true)}><Settings2 size={19}/></button></div></header><div className="chat-feed" ref={chatScroll}><div className="chat-column">{messages.length===0?<div className="welcome"><div className="welcome-glow"/><BrandMark/><h1>امروز چه چیزی خلق کنیم؟</h1><p>سؤال بپرس، تصویری بساز، صدایی ضبط کن یا فایل اضافه کن؛ همه در یک گفت‌وگو.</p><div className="suggestion-grid"><button onClick={()=>{setMode('image');setPrompt('یک منظره آرام و سینمایی از کویر ایران هنگام غروب، نور طلایی و جزئیات دقیق')}}><ImagePlus size={20}/><span><b>تصویر تازه بساز</b><small>از یک ایده شروع کن</small></span></button><button onClick={()=>{setMode('speech');setPrompt('سلام! به chatgptclone خوش آمدید. امروز چه کمکی از دستم برمی‌آید؟')}}><Volume2 size={20}/><span><b>متن را به صدا تبدیل کن</b><small>با صدای فارسی</small></span></button><button onClick={()=>selectFile('transcriptions')}><Mic size={20}/><span><b>صدا را بنویس</b><small>تبدیل گفتار به پرامپت</small></span></button><button onClick={()=>selectFile('edit')}><WandSparkles size={20}/><span><b>تصویری را ویرایش کن</b><small>بخشی از عکس را علامت بزن</small></span></button></div></div>:<div className="messages">{messages.map(m=><Message key={m.id} item={m} onEdit={editImage} onReuse={setPrompt}/>)}{busy&&<div className="thinking"><span/><span/><span/></div>}<div ref={bottomRef}/></div>}</div></div><Composer chatLocked={Boolean(activeChat?.locked)} selectedModel={prefs.selectedModel||'auto'} modelOptions={modelOptions.some(m=>m.id===prefs.selectedModel)?modelOptions:[{id:prefs.selectedModel||'auto'},...modelOptions]} onModelSelect={value=>updateChatPref({selectedModel:value})} reasoningEffort={prefs.reasoningEffort||'instant'} onEffortSelect={value=>updateChatPref({reasoningEffort:value})} dictating={dictating} toggleDictation={toggleDictation} mode={mode} setMode={setMode} value={prompt} setValue={setPrompt} send={send} busy={busy} stop={stop} attachment={file} setAttachment={setFile} openPick={selectFile} mask={mask} clearMask={()=>setMask(null)} recording={recording} record={record} menuOpen={menuOpen} toggleMenu={setMenuOpen} selectedAccount={account?.label} model={model} setModel={setModel} preferences={prefs} accountReady={connected} mentionItems={mentionItems}/></main><input ref={fileInput} hidden type="file" accept={pickMode.current==='transcriptions'?'audio/*':pickMode.current==='edit'||pickMode.current==='variation'?'image/*':'*/*'} onChange={e=>{receiveFile(e.target.files?.[0]);e.target.value=''}}/><SettingsModal open={settings} onOpenChange={setSettings} state={state} preferences={prefs} setPreferences={setPrefs} refresh={refresh} showToast={showToast} selectedAccount={accountId}/><Annotator open={Boolean(annotation)} source={annotation?.url} onClose={()=>{if(annotation?.url?.startsWith('blob:'))URL.revokeObjectURL(annotation.url);setAnnotation(null)}} onApply={applyMask}/>{toast&&<div role="status" className={'toast '+(toast.type==='error'?'toast-error':'')}><span>{toast.message}</span><button onClick={()=>setToast(null)} aria-label="بستن"><X size={15}/></button></div>}</div>
}
export default App
