const BASE = (import.meta.env.BASE_URL || '/').replace(/\/$/, '')
export const url = path => `${BASE}${path.startsWith('/') ? path : `/${path}`}`
let csrf = ''
export const setCsrf = value => {csrf = value || ''}
export async function call(path, {method='GET', body, form=false, signal}={}) {
  const headers = { 'x-cgc-ui':'1' }
  if(method !== 'GET' && csrf) headers['x-csrf-token']=csrf
  if(body != null && !form) headers['content-type']='application/json'
  const response = await fetch(url(path), {method,headers,credentials:'same-origin',body: body == null ? undefined : form ? body : JSON.stringify(body),signal})
  if(!response.ok){
    const info = await response.json().catch(()=>({}))
    throw new Error(info?.error?.message || info?.message || `خطا در درخواست (${response.status})`)
  }
  const type=response.headers.get('content-type')||''
  if(response.status===204) return null
  if(type.includes('application/json')) return response.json()
  if(type.startsWith('audio/') || type.startsWith('image/') || type.includes('application/octet-stream')) return response.blob()
  return response.text()
}
export async function streamChat(body, onEvent, signal) {
  const response=await fetch(url('/panel/chat'),{method:'POST',credentials:'same-origin',headers:{'content-type':'application/json','x-csrf-token':csrf,'x-cgc-ui':'1'},body:JSON.stringify(body),signal})
  if(!response.ok){ const info=await response.json().catch(()=>({})); throw new Error(info?.error?.message||info?.message||`خطا ${response.status}`)}
  const reader=response.body.getReader(),decoder=new TextDecoder()
  let pending=''
  while(true){
    const {value,done}=await reader.read();if(done)break
    pending+=decoder.decode(value,{stream:true})
    const parts=pending.split('\n\n');pending=parts.pop()
    for(const part of parts){for(const line of part.split('\n')){
      if(!line.startsWith('data:'))continue
      try{onEvent(JSON.parse(line.slice(5).trim()))}catch{}
    }}
  }
}
export async function blobToFile(blob,name){return new File([blob],name,{type:blob.type||'application/octet-stream'})}

export async function uploadBytes(path,blob){
  const response=await fetch(url(path),{method:'POST',credentials:'same-origin',headers:{'x-cgc-ui':'1','x-csrf-token':csrf,'content-type':'application/octet-stream','x-cgc-media-type':(blob.type||'application/octet-stream').split(';')[0].trim()},body:blob})
  if(!response.ok){const info=await response.json().catch(()=>({}));throw new Error(info?.error?.message||`ذخیره فایل ناموفق بود (${response.status})`)}
  return response.json()
}
