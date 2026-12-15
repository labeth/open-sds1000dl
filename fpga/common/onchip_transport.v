// ENGMODEL-OWNER-UNIT: FU-RTL-ACQ-SRAM-TRANSPORT
// The record in on-chip memory (the DL+ board has no external SRAM, spec 12
// section 5): sram_transport's command, write, read, done and position
// behaviour, word for word and clock for clock, against an M9K array of
// 2^AW words in place of the board SRAM and its address counter.
//
// The array behaves as the board SRAM does towards sram_transport: each
// pulse (K2 on the CML+) transfers one word at the address counter, which
// is position, and advances it; a write stores the word the pulse drives; a
// read loads a two-stage output pipeline, whose second stage is captured on
// the next clock. A fresh read therefore still emits its flush pulse, a
// continued read still starts with the prefetched word, and a discard still
// moves the counter without data, so the host's address arithmetic (origin,
// record start, position, seeks) holds modulo 2^AW. A write lands at the
// counter of its own pulse at any pulse spacing (the CML+ SRAM stores spaced
// writes one word later; top.v's origin follows the array).
// TRLC-LINKS: REQ-SDS-044
module onchip_transport #(parameter AW=13,CONTINUOUS_ONLY=0)(
 input wire clk,reset,locked,rewind,
 input wire command,command_read,command_discard,command_continue,
 input wire [AW:0] command_count,
 output wire ready,
 input wire [31:0] write_data,input wire write_valid,write_stop,
 output wire write_ready,
 output reg [31:0] read_data=0,output reg read_valid=0,
 output reg done=0,output reg [AW-1:0] position=0
);
 localparam READ_DELAY=0;
 localparam IDLE=0,SETUP=1,WRITE=2,HOLD=3,READ=4,FLUSH=5,DRAIN=6,VALIDATE=7;
 (* syn_encoding = "user" *) reg [7:0] state=8'b1;
 // Dedicated copies drive the count bank without the bus/state fanout.
 (* preserve, dont_merge *) reg count_idle=1,count_read=0;
 reg reading=1,discard=0,continuous=0,continuing=0;
 reg [3:0] wait_count=0;reg wait_last=0,drain_last=0;
 reg [AW:0] remaining=0;reg remaining_last=0,stop_requested=0;
 // Track the upper-zero predicate across decrements so the terminal-word
 // decision only compares a small low slice on the 250 MHz read path.
 localparam LOW_BITS=AW<8 ? AW : 8;
 reg remaining_upper_zero=0;
 // Capture legality with the command. VALIDATE consumes this registered
 // result, keeping the wide count comparison off the state-transition path.
 reg legal_command=0;
 wire count_low_nonzero=|command_count[AW-1:0];
 // Range is exactly 0..2^AW, so no magnitude carry chain is needed.
 wire count_legal=command_count[AW] ? !count_low_nonzero : (!command_read || count_low_nonzero);
 reg [31:0] captured=0;
 (* preserve *) reg write_queued=0;
 reg [31:0] queued_data=0;
 reg [2+READ_DELAY:0] read_tags=0;
 wire write_step=state[WRITE] && !stop_requested && write_valid;
 wire read_step=state[READ] && !discard;
 // Dedicated pulse register removes the high-fanout state decode from the
 // external clock output path. This is the same next-cycle pulse sequence.
 (* preserve *) reg pulse=0;
 wire next_read_pulse=(state[SETUP] && wait_last && reading) ||
   (state[READ] && (!remaining_last || (!discard && !continuing)));

 assign ready=state[IDLE] && locked && !reset;
 assign write_ready=state[WRITE] && !stop_requested && !reset;
 // The array: one port writes, one reads, both at the counter.
 (* ramstyle="M9K" *) reg [31:0] mem[0:(1<<AW)-1];
 reg [31:0] stage1=0,stage2=0;
 wire enabled=locked && !reset && !rewind;
 always @(posedge clk)begin
  if(pulse && enabled && !reading)mem[position]<=queued_data;
  if(pulse && enabled && reading)stage1<=mem[position];
  if(pulse && enabled && reading)stage2<=stage1;
  captured<=stage2;
 end
 always @(posedge clk) begin
  write_queued<=write_step;
  pulse<=write_step || next_read_pulse;
  queued_data<=write_data; // Validity travels separately in write_queued.
  read_data<=captured;
  read_valid<=continuing ? read_tags[1+READ_DELAY] : read_tags[2+READ_DELAY];
  read_tags<={read_tags[1+READ_DELAY:0],read_step};
  done<=0;
  if(CONTINUOUS_ONLY)stop_requested<=write_stop;
  wait_last<=wait_count==14;drain_last<=wait_count==6;
  if(reset || !locked) begin
   count_idle<=1;count_read<=0;
   state<=8'b1;reading<=1;position<=0;write_queued<=0;pulse<=0;stop_requested<=0;read_tags<=0;read_valid<=0;
  end else begin
   count_idle<=(state[IDLE] && !command) || (state[VALIDATE] && !legal_command) || (state[HOLD] && wait_last) || (state[DRAIN] && drain_last);
   count_read<=(state[SETUP] && wait_last && reading) || (state[READ] && !remaining_last);
   if(rewind)position<=0;else if(pulse)position<=position+1'b1;
   state[IDLE]<=(state[IDLE] && !command) || (state[VALIDATE] && !legal_command) || (state[HOLD] && wait_last) || (state[DRAIN] && drain_last);
   state[VALIDATE]<=state[IDLE] && command;
   state[SETUP]<=(state[VALIDATE] && legal_command) || (state[SETUP] && !wait_last);
   state[WRITE]<=(state[SETUP] && wait_last && !reading) || (state[WRITE] && !stop_requested);
   state[HOLD]<=(state[WRITE] && stop_requested) || (state[HOLD] && !wait_last);
   state[READ]<=(state[SETUP] && wait_last && reading) || (state[READ] && !remaining_last);
   state[FLUSH]<=state[READ] && remaining_last && !discard && !continuing;
   state[DRAIN]<=state[FLUSH] || (state[READ] && remaining_last && (discard || continuing)) || (state[DRAIN] && !drain_last);
   if(state[IDLE] && command)begin
    stop_requested<=0;reading<=command_read;discard<=command_discard;continuous<=CONTINUOUS_ONLY || command_count==0;
    continuing<=command_continue;
   end
   if(!CONTINUOUS_ONLY && state[WRITE])stop_requested<=write_stop || (!CONTINUOUS_ONLY && write_step && !continuous && remaining_last);
   if(state[HOLD] && wait_last)reading<=1;
   done<=(state[HOLD] && wait_last) || (state[DRAIN] && drain_last);
  end
  if(state[SETUP] || state[HOLD] || state[DRAIN])wait_count<=wait_count+1'b1;else wait_count<=0;
  // Speculative terminal predicates settle during SETUP. At the borrow
  // boundary low==0 cannot be terminal, so precomputing upper-zero is safe
  // even across a stalled finite write. No state enable on the wide compare.
  remaining_upper_zero<=remaining[AW:LOW_BITS]==0 ||
   (remaining[AW:LOW_BITS]==1 && remaining[LOW_BITS-1:0]==0);
  remaining_last<=remaining_upper_zero && ((state[READ] || (!CONTINUOUS_ONLY && write_step && !continuous)) ?
   remaining[LOW_BITS-1:0]==2 : remaining[LOW_BITS-1:0]==1);
  if(count_idle)begin
   remaining<=command_count;
   legal_command<=(CONTINUOUS_ONLY && !command_read) || count_legal;
  end
  else if(count_read || (!CONTINUOUS_ONLY && write_step && !continuous))begin
   remaining<=remaining-1'b1;
  end
 end
endmodule
