// Allocate only presentation space. Explicit user widths and result-set geometry remain unchanged.
export function tableColumnLayout(columns,{viewportWidth=0,detailWidth=0,resultMode=false}={}){
 const sizes=Object.fromEntries(columns.map(column=>[column.id,column.size]))
 const baseWidth=columns.reduce((sum,column)=>sum+column.size,detailWidth)
 const extra=Math.max(0,viewportWidth-baseWidth)
 if(!resultMode&&extra>0){
  let flexible=columns.filter(column=>column.flex&&!column.resized)
  // A hidden title column must not leave the remaining list occupying only part of the workspace.
  if(!flexible.length&&!columns.some(column=>column.flex)){
   const candidates=columns.filter(column=>!column.selection&&!column.resized&&column.pinned!=='right')
   const widest=candidates.reduce((best,column)=>!best||column.size>best.size?column:best,null)
   flexible=widest?[widest]:[]
  }
  if(flexible.length)for(const column of flexible)sizes[column.id]+=extra/flexible.length
  // A capped reading column must not leave the list wider than the workspace;
  // any remaining space goes to the other readable columns instead.
  if(columns.some(column=>column.maxSize)){
   let overflow=0
   for(const column of flexible)if(column.maxSize&&sizes[column.id]>column.maxSize){overflow+=sizes[column.id]-column.maxSize;sizes[column.id]=column.maxSize}
   let room=columns.filter(column=>!column.maxSize&&!column.resized&&!column.selection&&!column.pinned).reduce((sum,column)=>sum+Math.max(0,(column.maxSize||column.growLimit||column.size*1.5)-sizes[column.id]),0)
   for(const column of columns){
    if(!overflow||!room)break
    if(column.maxSize||column.resized||column.selection||column.pinned)continue
    const share=Math.min(overflow*((column.maxSize||column.growLimit||column.size*1.5)-sizes[column.id])/room,overflow)
    sizes[column.id]+=share;overflow-=share
   }
  }
 }
 return {sizes,totalWidth:columns.reduce((sum,column)=>sum+sizes[column.id],detailWidth)}
}
