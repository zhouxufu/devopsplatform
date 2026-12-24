export function handoffEntry(hash){
 const match=/^#\/api-center\/handoffs\/([1-9]\d{0,17})$/.exec(hash)
 return match?'#/handoffs/'+match[1]:''
}
export function handoffLink(origin,id){return origin+'/#/api-center/handoffs/'+id}
