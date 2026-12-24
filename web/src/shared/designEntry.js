export function designRoute(hash){
 const match = /^#\/(designs|work\/[1-9]\d{0,18}\/design)\/?(?:\?([^#]*))?$/.exec(hash)
 if(!match)return ''
 const params = new URLSearchParams(match[2])
 const safe = new URLSearchParams()
 if(params.get('return')==='designs')safe.set('return','designs')
 if(match[1]==='designs'||safe.has('return')){
  const query = params.get('q')
  if(query && query.length<=160)safe.set('q',query)
  if(['bug','requirement'].includes(params.get('kind')))safe.set('kind',params.get('kind'))
  if(/^[1-9]\d{0,5}$/.test(params.get('page')))safe.set('page',params.get('page'))
 }
 return '#/'+match[1]+(safe.size?'?'+safe:'')
}

export function designEntry(hash){
 return hash.startsWith('#/research/') ? designRoute('#'+hash.slice('#/research'.length)) : ''
}
