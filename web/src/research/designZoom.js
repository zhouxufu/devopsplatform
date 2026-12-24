export function isZoomWheel(event){
 return !!event.deltaY && (event.ctrlKey || (!event.shiftKey && Math.abs(event.deltaX)<=Math.abs(event.deltaY)))
}

export function wheelScale(event,height){
 const unit=event.deltaMode===1?16:event.deltaMode===2?height:1
 const delta=event.deltaY*unit*(event.ctrlKey?0.01:0.002)
 return Math.exp(-Math.max(-0.45,Math.min(0.45,delta)))
}

export function anchoredScroll(scroll,offset,previous,next){
 return (scroll+offset)*next/previous-offset
}

export function boundedScale(scale){
 return Math.max(0.03,Math.min(4,scale))
}
