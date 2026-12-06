import {call,uploadBytes} from './api.js'
const DB='chatgptclone-media-v1', STORE='blobs'
let dbp=null
function open(){if(!dbp)dbp=new Promise((resolve,reject)=>{
  const req=indexedDB.open(DB,1)
  req.onupgradeneeded=()=>req.result.createObjectStore(STORE)
  req.onsuccess=()=>resolve(req.result);req.onerror=()=>reject(req.error)
});return dbp}
export async function putMedia(blob){
 const result=await uploadBytes('/panel/media',blob)
 return result.id
}
export async function getMedia(id){if(!id)return null;if(/^md_[a-f0-9]{32}$/.test(id))return call('/panel/media/'+id);const db=await open();return new Promise((resolve,reject)=>{
  const tx=db.transaction(STORE,'readonly'),req=tx.objectStore(STORE).get(id)
  req.onsuccess=()=>resolve(req.result||null);req.onerror=()=>reject(req.error)
})}
export function dataUrlToBlob(data){const [head,body]=data.split(',',2);const type=head.match(/data:([^;]+)/)?.[1]||'application/octet-stream';const bytes=atob(body);const out=new Uint8Array(bytes.length);for(let i=0;i<bytes.length;i++)out[i]=bytes.charCodeAt(i);return new Blob([out],{type})}
export async function imageResults(value){
  const rows=Array.isArray(value?.data)?value.data:[]
  const images=[]
  for(const row of rows){
    if(row.b64_json){const blob=dataUrlToBlob(`data:image/png;base64,${row.b64_json}`);images.push({blob,url:URL.createObjectURL(blob)})}
    else if(row.url){images.push({blob:null,url:row.url})}
  }
  return images
}
export function downloadBlob(blob,name){const u=URL.createObjectURL(blob),a=document.createElement('a');a.href=u;a.download=name;document.body.appendChild(a);a.click();a.remove();setTimeout(()=>URL.revokeObjectURL(u),4000)}
export function getTimeline(phone,chatId){try{return JSON.parse(localStorage.getItem(`chatgptclone-timeline:${phone}:${chatId}`)||'[]')}catch{return []}}
export function saveTimeline(phone,chatId,items){try{localStorage.setItem(`chatgptclone-timeline:${phone}:${chatId}`,JSON.stringify(items.map(({localUrl,blob,...rest})=>rest).slice(-200)))}catch{}}
