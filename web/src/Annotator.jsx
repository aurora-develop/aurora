import React,{useEffect,useRef,useState} from 'react'
import { ArrowLeft, Brush, Eraser, RotateCcw, X } from 'lucide-react'
import { Button, Dialog, DialogContent, DialogDescription, DialogTitle } from './components/ui.jsx'

export default function Annotator({open,onClose,source,onApply}){
 const imageRef=useRef(null),canvasRef=useRef(null),wrapRef=useRef(null),dragRef=useRef(false),[size,setSize]=useState(35),[strokes,setStrokes]=useState(0)
 useEffect(()=>{
  if(!open||!source)return
  const canvas=canvasRef.current;if(!canvas)return
  const img=new Image()
  img.onload=()=>{
    const w=img.naturalWidth,h=img.naturalHeight
    const cap=Math.min(1,2048/Math.max(w,h));canvas.width=Math.max(1,Math.round(w*cap));canvas.height=Math.max(1,Math.round(h*cap))
    const ctx=canvas.getContext('2d');ctx.clearRect(0,0,canvas.width,canvas.height);setStrokes(0)
  }
  img.src=source
 },[source,open])
 function point(e){const rect=canvasRef.current.getBoundingClientRect();return {x:(e.clientX-rect.left)*canvasRef.current.width/rect.width,y:(e.clientY-rect.top)*canvasRef.current.height/rect.height}}
 function paint(e){if(!dragRef.current)return;const canvas=canvasRef.current,ctx=canvas.getContext('2d');const {x,y}=point(e);ctx.globalCompositeOperation='source-over';ctx.fillStyle='rgba(65,164,235,.78)';ctx.beginPath();ctx.arc(x,y,size*canvas.width/700,0,Math.PI*2);ctx.fill()}
 function start(e){dragRef.current=true;e.currentTarget.setPointerCapture(e.pointerId);paint(e);setStrokes(n=>n+1)}
 function end(){dragRef.current=false}
 function clear(){const c=canvasRef.current;c?.getContext('2d').clearRect(0,0,c.width,c.height);setStrokes(0)}
 function apply(){const c=canvasRef.current;if(!c||!strokes)return;const mask=document.createElement('canvas');mask.width=c.width;mask.height=c.height;const ctx=mask.getContext('2d');ctx.fillStyle='white';ctx.fillRect(0,0,mask.width,mask.height);ctx.globalCompositeOperation='destination-out';ctx.drawImage(c,0,0);mask.toBlob(b=>{if(b)onApply(new File([b],'edit-mask.png',{type:'image/png'}))},'image/png')}
 return <Dialog open={open} onOpenChange={v=>!v&&onClose()}><DialogContent className="annotator-dialog"><div className="annotator-header"><DialogTitle>ویرایش بخشی از تصویر</DialogTitle><DialogDescription>ناحیه موردنظر را رنگ کن؛ سپس دستور ویرایش را در چت بنویس.</DialogDescription></div><div className="annotator-stage" ref={wrapRef}>{source&&<img ref={imageRef} src={source} alt="تصویر قابل ویرایش"/>}<canvas ref={canvasRef} onPointerDown={start} onPointerMove={paint} onPointerUp={end} onPointerCancel={end}/></div><div className="annotator-controls"><span><Brush size={16}/> قلم</span><input aria-label="اندازه قلم" type="range" min="8" max="100" value={size} onChange={e=>setSize(Number(e.target.value))}/><Button variant="ghost" onClick={clear}><RotateCcw size={16}/> پاک کردن نشان‌ها</Button><div className="grow"/><Button onClick={apply} disabled={!strokes}><ArrowLeft size={16}/> ادامه و نوشتن دستور</Button></div></DialogContent></Dialog>
}
