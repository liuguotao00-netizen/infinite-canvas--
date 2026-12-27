import {test,expect} from "vitest";
import {normalizeCanvasAgentAction} from "./canvas-agent-tools";
test.each(["generate_image","edit_image","generate_video","generate_audio"])("%s 从模型调用到执行保留节点和选模",name=>{
 const args={nodeId:"target",prompt:"测试",sourceNodeIds:["src"],channelId:"ch",modelKey:"model",...(name==="generate_video"?{generateAudio:false,seconds:5}:name==="generate_audio"?{voice:"alice"}:{count:1})};
 expect(normalizeCanvasAgentAction(name,args,"call")).toEqual({name,id:"call",arguments:args});
});
