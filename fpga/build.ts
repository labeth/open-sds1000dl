// ENGMODEL-OWNER-UNIT: FU-FPGA-BUILD
// Builds the DL+ board's FPGA image for the EP4CE10F17C8 with headless
// Quartus 21.1 Lite:
//
//   node --experimental-strip-types fpga/build.ts [--image=general] [--encode=100|125] [--seed=N] [--prepare-only] [--install]
//
// One image, general: common/ (the acquisition top, the on-chip record and
// its transport, the two-converter front end, panel scan, clocks and GPMC)
// plus trigger/ (decoded events, sequence trigger, envelope recall) and the
// UART, I2C and SPI triggers; decimation picks samples (a 16k record cannot
// low-pass a slow screen without averaging its signal away) or, asked to,
// keeps each bucket's extremes (peak detect, PEAK_DECIM). The DL+ board has no
// external SRAM (spec 12), so the CML+'s SRAM images (stream, bits,
// stacking) do not exist here.
//
// --encode is the converter clock in MHz: 100 (default; the CML+ bench's
// 100 MS/s converters) or 125 (a DL+ board's fast clock). The 125 MHz image
// builds as general125. A build that fails timing or its checks never
// publishes. --install copies a passing build into bitstreams/ and records
// it in the manifest.
import {readFileSync,writeFileSync,copyFileSync,mkdirSync,mkdtempSync,openSync,closeSync,statSync,symlinkSync,renameSync,existsSync} from 'node:fs';
import {dirname,join,basename} from 'node:path';
import {fileURLToPath} from 'node:url';
import {spawnSync} from 'node:child_process';
import {createHash} from 'node:crypto';

const root=dirname(fileURLToPath(import.meta.url));
const args=process.argv.slice(2);
const flag=(f:string)=>args.includes(f);
const value=(k:string)=>args.find(a=>a.startsWith(k+'='))?.slice(k.length+1);
if(args.some(a=>!['--prepare-only','--install'].includes(a) && !/^--image=\w+$/.test(a) && !/^--seed=\d+$/.test(a) && !/^--encode=\d+$/.test(a)))
 throw Error('usage: build.ts [--image=general] [--encode=100|125] [--seed=N] [--prepare-only] [--install]');

type Image={dir:string,files:string[],defines:string[],seed:number,trigger:boolean,precision:boolean,bare?:boolean,box?:boolean,pick?:boolean,pickAlt?:boolean};
// The DL+ common set: no SRAM transport, interleave gearbox or ten-core PLL.
const common=['record.v','onchip_transport.v','dl_frontend.v','panel_scan.v','gpmc_slave.v','ddio_pair.v','lanemap_seed.vh'];
const trigger=['sample_timeline.v','event_sequence.v','envelope_reduce.v','decoded_event_queue.v','decoded_event_bridge.v',
 'decoded_event_reader.v','decoded_event_transport.v','decoded_event_port.v'];
const images:Record<string,Image>={
 general:{dir:'images/general',files:['uart_trigger.v','i2c_trigger.v','spi_trigger.v'],
  defines:['TRIG_UART','TRIG_I2C','TRIG_SPI'],seed:3,trigger:true,precision:false,pick:true},
};
// M9K budget (46 blocks): the record 32, sequence trigger 3,
// event queue 4 (2^8 events), host buffer 4 (2^10 words); the host-side
// event reader holds its one event in registers.
const dlDefines=['DL_BOARD','DL_BUF_AW 10','DL_EVENT_AW 8','DL_EVENT_HOST_AW 0'];
const imageName=value('--image') ?? 'general';
const image=images[imageName];if(!image)throw Error('unknown image '+imageName);
const seed=Number(value('--seed') ?? image.seed);
const encode=Number(value('--encode') ?? 100);
if(encode!==100 && encode!==125)throw Error('--encode must be 100 or 125');
const name=encode===100 ? imageName : imageName+encode;

// One Quartus flow at a time on this host.
if(!flag('--prepare-only') && process.env.SDS_FPGA_BUILD_LOCKED!=='1'){
 const r=spawnSync('flock',['-n','/tmp/open-sds-quartus.lock',process.execPath,...process.execArgv,fileURLToPath(import.meta.url),...args],
  {stdio:'inherit',env:{...process.env,SDS_FPGA_BUILD_LOCKED:'1'}});
 if(r.error)throw r.error;
 process.exit(r.status ?? 1);
}

const products=join(root,'out',name);
mkdirSync(products,{recursive:true});
// A fresh project per build; a failed build never publishes.
const out=mkdtempSync(join(products,'build-'));
const inputs:Record<string,string>={};
const sha=(b:Buffer|string)=>createHash('sha256').update(b).digest('hex');
// TRLC-LINKS: REQ-SDS-210
function copy(source:string,file:string){copyFileSync(source,join(out,file));inputs[file]=sha(readFileSync(source));}
// TRLC-LINKS: REQ-SDS-210
function project(file:string,text:string){writeFileSync(join(out,file),text);inputs[file]=sha(text);}

// An image may name another image's file as dir/file (shared, not copied in the tree).
const imageFile=(f:string)=>f.includes('/') ? basename(f) : f;
const decimator=image.box ? ['box_decim.v'] : image.pick || image.pickAlt ? ['pick_decim.v'] : [];
const sources=[...(image.trigger ? trigger : []),...image.files.map(imageFile),...decimator];
for(const f of common)copy(join(root,'common',f),f);
for(const f of decimator)copy(join(root,'common',f),f);
for(const f of image.trigger ? trigger : [])copy(join(root,'trigger',f),f);
for(const f of image.files)copy(f.includes('/') ? join(root,'images',f) : join(root,image.dir,f),imageFile(f));

let defines:string[];
if(image.trigger){
 // The shared trigger project lists every decoder; keep this image's files only.
 const listed=new Set(['bench.v','gpmc_slave.v','ddio_pair.v','record.v','onchip_transport.v','dl_frontend.v','panel_scan.v',...sources]);
 let qsf=readFileSync(join(root,'trigger','project.qsf'),'utf8').split('\n')
  .filter(l=>!l.startsWith('set_global_assignment -name VERILOG_FILE ') || listed.has(l.slice('set_global_assignment -name VERILOG_FILE '.length)));
 for(const f of ['record.v','onchip_transport.v','dl_frontend.v','sample_timeline.v','event_sequence.v','envelope_reduce.v',
  'decoded_event_queue.v','decoded_event_bridge.v','decoded_event_reader.v','decoded_event_transport.v','decoded_event_port.v','panel_scan.v',
  ...image.files.map(imageFile),...decimator])if(!qsf.includes(`set_global_assignment -name VERILOG_FILE ${f}`))qsf.push(`set_global_assignment -name VERILOG_FILE ${f}`);
 qsf=qsf.map(l=>l.startsWith('set_global_assignment -name SEED ') ? `set_global_assignment -name SEED ${seed}` : l);
 qsf=qsf.map(l=>l==='set_global_assignment -name FITTER_EFFORT "STANDARD FIT"' ? 'set_global_assignment -name FITTER_EFFORT "AUTO FIT"' : l);
 // Placement and routing effort, but no extra physical synthesis, whose
 // duplicated registers fill the device.
 qsf.push('set_global_assignment -name ROUTER_TIMING_OPTIMIZATION_LEVEL MAXIMUM','set_global_assignment -name PLACEMENT_EFFORT_MULTIPLIER 4');
 project('bench.qsf',qsf.join('\n'));
 const sdc=readFileSync(join(root,'trigger','project.sdc'),'utf8');
 project('bench.sdc',(image.precision ? sdc : sdc.split('\n').filter(l=>!/precision/i.test(l)).join('\n')));
 // A bare image (stream) leaves out the protocol baseline (sequence trigger,
 // protocol scratch): it triggers on nothing and needs the room at 250 MHz.
 defines=[...(image.bare ? [] : ['UART_TRIGGER','PROTOCOL_SET']),...image.defines,...dlDefines,`ENC_MHZ ${encode}`,'INTERLEAVE','BURST_RECALL',...(image.precision || image.box || image.pick ? ['PRECISION'] : []),...(image.box ? ['BOX_DECIM'] : []),...(image.pick ? ['PICK_DECIM','PEAK_DECIM'] : []),...(image.pickAlt ? ['PICK_ALT'] : []),'HOST_READ_FIX'];
}else throw Error('every image here has the trigger set');
writeFileSync(join(out,'bench.v'),defines.map(d=>'`define '+d+'\n').join('')+readFileSync(join(root,'common','top.v'),'utf8'));
inputs['bench.v']=sha(readFileSync(join(out,'bench.v')));
writeFileSync(join(out,'bench.qpf'),'PROJECT_REVISION = "bench"\n');
writeFileSync(join(out,'inputs.json'),JSON.stringify(inputs,null,2)+'\n');
console.log(`Prepared ${out}`);
if(flag('--prepare-only'))process.exit(0);

const bin=process.env.QUARTUS_BIN || join(process.env.HOME!,'intelFPGA_lite/21.1/quartus/bin');
// TRLC-LINKS: REQ-SDS-210
function run(tool:string,argv:string[]){
 console.log(tool);
 const fd=openSync(join(out,tool+'.log'),'w');
 try{
  const r=spawnSync(join(bin,tool),argv,{cwd:out,stdio:['ignore',fd,fd]});
  if(r.error || r.status!==0)throw Error(`${tool} failed: ${r.error || r.status}; see ${out}/${tool}.log`);
 }finally{closeSync(fd);}
}
run('quartus_map',['bench']);
run('quartus_fit',['bench']);
run('quartus_sta',['bench']);
const summary=readFileSync(join(out,'output_files','bench.sta.summary'),'utf8');
const slack=[...summary.matchAll(/^Slack\s*:\s*([-+\d.]+)/gm)].map(m=>Number(m[1]));
if(!slack.length || slack.some(s=>!Number.isFinite(s)||s<0))throw Error('Timing failed or summary missing; refusing to publish');
run('quartus_asm',['bench']);
// Compressed: the device decompresses in passive serial, and an image of
// about half the bits switches in half the time (the shifting is the load).
run('quartus_cpf',['-c','-o','bitstream_compression=on','output_files/bench.sof','bench.rbf']);
const rbfSize=statSync(join(out,'bench.rbf')).size;
if(rbfSize<16384 || rbfSize>=368011)throw Error('Unexpected FPGA image size '+rbfSize);
const rbfSha=sha(readFileSync(join(out,'bench.rbf')));
writeFileSync(join(out,'image.json'),JSON.stringify({image:name,seed,sha256:rbfSha,minimumInternalSlackNs:Math.min(...slack),inputs},null,2)+'\n');
// One atomic pointer publishes the image and its provenance together.
const next=join(products,'next-'+basename(out));
symlinkSync(basename(out),next);
renameSync(next,join(products,'current'));
console.log(`Image: ${products}/current/bench.rbf sha256 ${rbfSha}; minimum internal slack ${Math.min(...slack)} ns`);
if(flag('--install')){
 copyFileSync(join(out,'bench.rbf'),join(root,'bitstreams',name+'.rbf'));
 const manifest=join(root,'bitstreams','images.json');
 const m=existsSync(manifest) ? JSON.parse(readFileSync(manifest,'utf8')) : {};
 m[name]={seed,sha256:rbfSha,inputs:sha(JSON.stringify(inputs))};
 writeFileSync(manifest,JSON.stringify(m,null,2)+'\n');
 console.log(`Installed bitstreams/${name}.rbf`);
}
