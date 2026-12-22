// ENGMODEL-OWNER-UNIT: FU-FPGA-BUILD
// Builds the DL+ board's FPGA image for the EP4CE10F17C8 with headless
// Quartus 21.1 Lite:
//
//   node --experimental-strip-types fpga/build.ts [--image=general|packet|frame|line|fast|qualify|probe|probepull] [--encode=100|125] [--seed=N] [--prepare-only] [--install]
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
import {cpSync,rmSync,readFileSync,writeFileSync,copyFileSync,mkdirSync,mkdtempSync,openSync,closeSync,statSync,symlinkSync,renameSync,existsSync} from 'node:fs';
import {dirname,join,basename} from 'node:path';
import {fileURLToPath} from 'node:url';
import {spawnSync} from 'node:child_process';
import {createHash} from 'node:crypto';

const root=dirname(fileURLToPath(import.meta.url));
const args=process.argv.slice(2);
const flag=(f:string)=>args.includes(f);
const value=(k:string)=>args.find(a=>a.startsWith(k+'='))?.slice(k.length+1);
if(args.some(a=>!['--prepare-only','--install'].includes(a) && !/^--image=\w+$/.test(a) && !/^--seed=\d+$/.test(a) && !/^--encode=\d+$/.test(a)))
 throw Error('usage: build.ts [--image=general|packet|frame|line|fast|qualify|probe|probepull] [--encode=100|125] [--seed=N] [--prepare-only] [--install]');

type Image={dir:string,files:string[],defines:string[],seed:number,seed125?:number,trigger:boolean,precision:boolean,bare?:boolean,box?:boolean,pick?:boolean,pickAlt?:boolean,probe?:boolean,pull?:boolean};
// The DL+ common set: no SRAM transport, interleave gearbox or ten-core PLL.
const common=['record.v','onchip_transport.v','dl_frontend.v','panel_scan.v','gpmc_slave.v','ddio_pair.v','lanemap_seed.vh'];
const trigger=['sample_timeline.v','event_sequence.v','envelope_reduce.v','decoded_event_queue.v','decoded_event_bridge.v',
 'decoded_event_reader.v','decoded_event_transport.v','decoded_event_port.v'];
const images:Record<string,Image>={
 general:{dir:'images/general',files:['uart_trigger.v','i2c_trigger.v','spi_trigger.v'],
  defines:['TRIG_UART','TRIG_I2C','TRIG_SPI'],seed:3,trigger:true,precision:false,pick:true},
 // The CML+'s protocol images on the DL+ base. Every one decimates by
 // picking, with peak detect, as general does: a 16k record cannot box-average
 // a slow screen without averaging its signal away.
 packet:{dir:'images/packet',files:['arinc429_trigger.v','can_trigger.v','flexray_trigger.v'],
  defines:['TRIG_ARINC','TRIG_CAN','TRIG_FLEXRAY','SEQUENCE_ONLY'],seed:7,trigger:true,precision:false,pick:true},
 frame:{dir:'images/packet',files:['mil1553_trigger.v','sent_trigger.v','line/usbls_trigger.v','line/protocol_scratch.v'],
  defines:['TRIG_MIL','TRIG_SENT','TRIG_USB','SEQUENCE_ONLY'],seed:5,seed125:7,trigger:true,precision:false,pick:true},
 line:{dir:'images/line',files:['manchester_receive.v','manchester_trigger.v','protocol_scratch.v'],
  defines:['TRIG_MAN','SEQUENCE_ONLY'],seed:3,trigger:true,precision:false,pick:true},
 // ADR-SAMPLE-DOMAIN-SPI: SPI, UART and I2C decoded and triggered on the samples.
 fast:{dir:'images/fast',files:['sample_bus.v','sample_edges.v','spi_sample.v','uart_sample.v','i2c_sample.v'],
  defines:['TRIG_UART','TRIG_I2C','TRIG_SPI','SAMPLE_BUS'],seed:3,trigger:true,precision:false,pick:true},
 // ADR-HARDWARE-QUALIFIERS, ADR-SYMBOL-TRIGGER: pulse, slope, video and zone
 // qualifiers and the symbol trigger, on the bare base.
 qualify:{dir:'images/qualify',files:['qual_trigger.v','zone_qual.v','sum_edge_pair.v','symbol_trigger.v'],
  defines:['QUAL_TRIGGER','SYMBOL_TRIGGER'],seed:52,trigger:true,precision:false,bare:true,pick:true},
 // ADR-DIAG-PROBE: the diagnostics stick's census images (probe_top.v,
 // DL_BOARD): every ball but the ARM bus and E3's and E4's encode legs an
 // input, without and with the weak pull-ups. Always at 100 MHz.
 probe:{dir:'images/probe',files:[],defines:[],seed:1,trigger:false,precision:false,probe:true},
 probepull:{dir:'images/probe',files:[],defines:[],seed:1,trigger:false,precision:false,probe:true,pull:true},
};
// M9K budget (46 blocks): the record 32, sequence trigger 3,
// event queue 4 (2^8 events), host buffer 4 (2^10 words); the host-side
// event reader holds its one event in registers.
const dlDefines=['DL_BOARD'];
const imageName=value('--image') ?? 'general';
const image=images[imageName];if(!image)throw Error('unknown image '+imageName);
const encode=Number(value('--encode') ?? 100);
const seed=Number(value('--seed') ?? (encode===125 ? image.seed125 : undefined) ?? image.seed);
if(encode!==100 && encode!==125)throw Error('--encode must be 100 or 125');
if(image.probe && encode!==100)throw Error('the probe images run at 100 MHz only');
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
// The probe's census balls (balls.txt): ball[i] for all but the last, M2,
// which is the image's mclk_in. The dedicated clock inputs (group clkin)
// have no weak pull-up.
const probeLines=image.probe ? readFileSync(join(root,image.dir,'balls.txt'),'utf8').split('\n').filter(l=>l && !l.startsWith('#')).map(l=>l.split(' ')) : [];
const probeBalls=probeLines.map(l=>l[0]);
if(image.probe){
 if(probeBalls.at(-1)!=='M2' || probeBalls.length>255)throw Error('balls.txt must end with M2 and list at most 255 balls');
 // probe_top.v drives its tests' balls by these indexes.
 const fixed:Record<number,string>={80:'sram.dq0',112:'sram.enable',113:'sram.direction',114:'sram.clock',115:'panel.load',116:'panel.clock',
  117:'panel.data',118:'panel.irq',119:'other.d1',120:'other.d2',121:'other.g2',122:'other.a11'};
 for(const [i,name] of Object.entries(fixed))if(probeLines[Number(i)]?.[1]!==name)throw Error(`balls.txt line ${i} is not ${name}`);
 // The DL+ build drives E3's and E4's legs: never a census ball.
 for(const b of ['K9','L10','L8','M7'])if(probeBalls.includes(b))throw Error(`balls.txt lists ${b}, an encode leg the image drives`);
 const qsf=readFileSync(join(root,image.dir,'project.qsf'),'utf8').trimEnd().split('\n')
  .map(l=>l.startsWith('set_global_assignment -name SEED ') ? `set_global_assignment -name SEED ${seed}` : l);
 // The six clock inputs, last before M2, are probe_top's clkin port.
 const clkin=probeLines.length-7;
 if(probeLines.slice(clkin,-1).some(l=>l[2]!=='clkin') || probeLines.slice(0,clkin).some(l=>l[2]==='clkin'))throw Error('balls.txt must list the six clkin balls last before M2');
 probeBalls.slice(0,-1).forEach((b,i)=>qsf.push(`set_location_assignment PIN_${b} -to ${i<clkin ? `ball[${i}]` : `clkin[${i-clkin}]`}`));
 qsf.push('set_instance_assignment -name IO_STANDARD "3.3-V LVTTL" -to clkin[*]');
 if(image.pull)probeLines.slice(0,clkin).forEach((l,i)=>qsf.push(`set_instance_assignment -name WEAK_PULL_UP_RESISTOR ON -to ball[${i}]`));
 // probe_top's parameters: the count of balls and the pull-up build.
 qsf.push(`set_parameter -name N ${probeBalls.length}`,`set_parameter -name PULLED ${image.pull ? 1 : 0}`);
 project('bench.qsf',qsf.join('\n')+'\n');
 project('bench.sdc',readFileSync(join(root,image.dir,'project.sdc'),'utf8'));
 defines=[];
}else if(image.trigger){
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
 defines=[...(image.bare ? [] : ['UART_TRIGGER','PROTOCOL_SET']),...image.defines,...dlDefines,...(encode===125 ? ['ENC_125','SPLIT_CAPTURE'] : []),'INTERLEAVE','BURST_RECALL',...(image.precision || image.box || image.pick ? ['PRECISION'] : []),...(image.box ? ['BOX_DECIM'] : []),...(image.pick ? ['PICK_DECIM','PEAK_DECIM'] : []),...(image.pickAlt ? ['PICK_ALT'] : []),'HOST_READ_FIX'];
}else throw Error('every image here has the trigger set');
if(image.probe)writeFileSync(join(out,'bench.v'),'`define DL_BOARD\n'+readFileSync(join(root,image.dir,'probe_top.v'),'utf8'));
else writeFileSync(join(out,'bench.v'),defines.map(d=>'`define '+d+'\n').join('')+readFileSync(join(root,'common','top.v'),'utf8'));
inputs['bench.v']=sha(readFileSync(join(out,'bench.v')));
writeFileSync(join(out,'bench.qpf'),'PROJECT_REVISION = "bench"\n');
if(!image.probe)inputs['comp_square.tcl']=sha(readFileSync(join(root,'comp_square.tcl')));
writeFileSync(join(out,'inputs.json'),JSON.stringify(inputs,null,2)+'\n');
console.log(`Prepared ${out}`);
if(flag('--prepare-only'))process.exit(0);

const bin=process.env.QUARTUS_BIN || join(process.env.HOME!,'intelFPGA_lite/21.1/quartus/bin');
// addCompSquare gives ball A11 the 1 kHz probe-compensation square, by an edit
// of the fitted netlist (comp_square.tcl) that leaves its placement and timing
// as they are, then times the image again and simulates the added cells from
// the final netlist: an image whose square is not 1 kHz at 50 % never publishes.
// TRLC-LINKS: REQ-SDS-295
function addCompSquare(){
 const report=readFileSync(join(out,'output_files','bench.sta.rpt'),'utf8');
 const period=Number(report.match(/^; pll\|pll\|\S*clk\[2\] *; Generated *; *([\d.]+) *;/m)?.[1]);
 const steps=500000/period;
 if(!Number.isInteger(steps))throw Error(`A11: no whole count of the ${period} ns clock in half of 1 ms`);
 // Quartus may refuse the cells it is given, or route them badly: the next
 // attempt starts from the same fit with others.
 const worst=()=>Math.min(...[...readFileSync(join(out,'output_files','bench.sta.summary'),'utf8').matchAll(/^Slack\s*:\s*([-+\d.]+)/gm)].map(m=>Number(m[1])));
 const fitted=worst(),dirs=['db','incremental_db','output_files'].filter(d=>existsSync(join(out,d)));
 if(!(fitted>=0))return; // the build refuses it below
 for(const d of dirs)cpSync(join(out,d),join(out,'fit-'+d),{recursive:true});
 for(let attempt=0;;attempt++){
  try{
   run('quartus_cdb',['-t',join(root,'comp_square.tcl'),'bench',String(steps),String(attempt)]);
   run('quartus_sta',['bench']);
   if(worst()>=0){console.log(`A11: added at attempt ${attempt}; slack ${fitted} ns before, ${worst()} ns after`);break;}
  }catch(e){if(attempt===5)throw e;}
  if(attempt===5)throw Error('A11: no place for the square keeps the timing');
  for(const d of dirs){rmSync(join(out,d),{recursive:true});cpSync(join(out,'fit-'+d),join(out,d),{recursive:true});}
 }
 for(const d of dirs)rmSync(join(out,'fit-'+d),{recursive:true});
 run('quartus_eda',['bench','--simulation','--tool=modelsim_oem','--format=verilog']);
 const cells=[...readFileSync(join(out,'simulation','modelsim','bench.vo'),'utf8')
  .matchAll(/^(?:cycloneive_\w+|dffeas) (\\\S+ |\w+)\s*\([\s\S]*?^\/\/ synopsys translate_on/gm)];
 const added=cells.filter(c=>c[1].startsWith('comp_square')).map(c=>c[0]).join('\n');
 const pin=cells.find(c=>c[1].trim()==='\\a11~output')?.[0].match(/\.i\((.*?)\)/)?.[1];
 const clocks=[...new Set([...added.matchAll(/\.clk\((.*?)\),/g)].map(m=>m[1]))];
 if(!pin || clocks.length!==1)throw Error('A11: the added cells are not in the netlist');
 const nets=[...new Set([...added.matchAll(/\((\\comp_square\S+ )\)/g)].map(m=>m[1]))];
 const bench=join(out,'comp_square_tb.v');
 writeFileSync(bench,['`timescale 1ps/1ps','module tb;','wire gnd=0,vcc=1;tri1 devclrn,devpor,devoe;',
  `reg ck=0;always #(${period*500}) ck=~ck;`,...nets.map(n=>`wire ${n};`),added.replaceAll(`(${clocks[0]})`,'(ck)'),
  `wire sq=${pin};time rise=0,fall=0;integer n=0;`,'always @(negedge sq)fall=$time;',
  'always @(posedge sq)begin if(n>0)$display("%0d %0d",$time-rise,fall-rise);rise=$time;n=n+1;if(n==4)$finish;end',
  "initial begin #(64'd6000000000);$finish;end",'endmodule',''].join('\n'));
 const lib=join(bin,'..','eda','sim_lib');
 const built=spawnSync('iverilog',['-g2012','-s','tb','-o',bench+'vp',bench,join(lib,'cycloneive_atoms.v'),join(lib,'altera_primitives.v')],{encoding:'utf8'});
 if(built.status!==0)throw Error('A11: iverilog: '+(built.error || built.stderr));
 const periods=spawnSync('vvp',['-N',bench+'vp'],{encoding:'utf8'}).stdout.trim().split('\n').filter(l=>/^\d+ \d+$/.test(l));
 if(periods.length!==3 || periods.some(l=>l!=='1000000000 500000000'))throw Error('A11 is not 1 kHz at 50 %: '+periods.join(', '));
 console.log('A11: 1 kHz at 50 % in the final netlist');
}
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
if(!image.probe)addCompSquare();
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
