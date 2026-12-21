// ENGMODEL-OWNER-UNIT: FU-RTL-ACQ-SRAM-INTERLEAVE
`timescale 1ns/1ps
// DL+ clocks and converter front end (spec 12 sections 3 and 4).
//
// One PLL from the 100 MHz reference M2 gives every fabric clock:
//   core     the encode clock at 0 degrees: E3's encode pair and the
//            acquisition logic (one 32-bit word per clock);
//   enc180   the encode clock at 180 degrees: E4's encode pair;
//   enc90    the encode clock at 90 degrees: E4's encode pair in the
//            one-channel 500 MS/s mode (spec 03 section 1; dl_encsel);
//   halfclk  half the encode clock, in phase with core: the protocol
//            receivers, the precision tail's packing side and the host
//            buffer's write port, two words per clock as on the CML+.
// ENC_MHZ is 100 (the CML+ bench's 100 MS/s AD9288s) or 125 (1.25 x M2, a
// real DL+'s fast clock). The VCO stays at 1000 MHz for both.
// TRLC-LINKS: REQ-SDS-039, REQ-SDS-042
module dl_pll #(parameter ENC_MHZ=100)(input refclk,output core,enc180,enc90,halfclk,locked);
 localparam MUL=ENC_MHZ==125 ? 5 : 1,DIV=ENC_MHZ==125 ? 4 : 1;
 // Half and a quarter of a period of the encode clock, in ps.
 localparam HALF_PS=ENC_MHZ==125 ? "4000" : "5000",QUARTER_PS=ENC_MHZ==125 ? "2000" : "2500";
 wire [4:0] clocks;
 altpll #(.inclk0_input_frequency(10000),.intended_device_family("Cyclone IV E"),
 .clk0_multiply_by(MUL),.clk0_divide_by(DIV),.clk0_duty_cycle(50),.clk0_phase_shift("0"),
 .clk1_multiply_by(MUL),.clk1_divide_by(DIV),.clk1_duty_cycle(50),.clk1_phase_shift(HALF_PS),
 .clk2_multiply_by(MUL),.clk2_divide_by(2*DIV),.clk2_duty_cycle(50),.clk2_phase_shift("0"),
 .clk3_multiply_by(MUL),.clk3_divide_by(DIV),.clk3_duty_cycle(50),.clk3_phase_shift(QUARTER_PS),
 .compensate_clock("CLK0"),.operation_mode("NORMAL"),.width_clock(5),
 .port_inclk0("PORT_USED"),.port_clk0("PORT_USED"),.port_clk1("PORT_USED"),.port_clk2("PORT_USED"),.port_clk3("PORT_USED"),.port_locked("PORT_USED")) pll(
 .inclk({1'b0,refclk}),.clk(clocks),.locked(locked),.areset(1'b0),.pfdena(1'b1),.pllena(1'b1),
 .clkena(6'b111111),.extclkena(4'b1111),.fbin(1'b1),.clkswitch(1'b0),.scanclk(1'b0),
 .scanclkena(1'b0),.scandata(1'b0),.configupdate(1'b0),.phasecounterselect(4'b0),
 .phasestep(1'b0),.phaseupdown(1'b0),.scanaclr(1'b0),.scanread(1'b0),.scanwrite(1'b0));
 assign core=clocks[0];assign enc180=clocks[1];assign halfclk=clocks[2];assign enc90=clocks[3];
endmodule

// E4's encode clock: enc180, or enc90 in the one-channel 500 MS/s mode (spec
// 03 section 1, spec 02 section 2.4: the second encode clock moves from 180
// to 90 degrees). A global clock control block selects it; quad changes only
// with the front end stopped (the app writes register 15 before a run), so
// the switch's glitch reaches no capture, and adc_dual's warm-up covers the
// converters' recovery.
// TRLC-LINKS: REQ-SDS-293
module dl_encsel(input enc180,enc90,quad,output enc);
`ifdef SIM
 assign enc=quad ? enc90 : enc180;
`else
 altclkctrl #(.clock_type("GLOBAL CLOCK"),.intended_device_family("Cyclone IV E"),.number_of_clocks(4),
  .ena_register_mode("none"),.use_glitch_free_switch_over_implementation("OFF"),.lpm_type("altclkctrl")) sel(
  .inclk({enc90,enc180,2'b00}),.clkselect({1'b1,quad}),.ena(1'b1),.outclk(enc));
`endif
endmodule

// Two AD9288 pairs, E3 on core (0 degrees) and E4 on enc (dl_encsel: 180
// degrees, or 90 in the one-channel mode), four cores.
//
// Each pair's legs are complementary: the leg that rises at the pair's base
// phase clocks one core, the other leg rises half a period later. The leg
// polarities are the CML+'s (CML spec 12 section 4.1): E3's enc_n (L10)
// rises at its base and clocks CH1, its enc_p (K9) clocks CH2; E4's enc_p
// (L8) rises at its base and clocks CH1, its enc_n (M7) clocks CH2. With E3's
// base at 0 and E4's at half a period (T/2):
//
//   E3.CH1 at 0     E3.CH2 at T/2     E4.CH1 at T/2     E4.CH2 at T (= 0)
//
// so input C1 has E3.CH1 and E4.CH1 half a period apart, and C2 has E4.CH2
// and E3.CH2 half a period apart, both channels sampled at the same two
// instants.
//
// Lanes are registered in the IOE on the inverse of their pair's encode
// clock (T/2 after its base), as on the CML+. A capture holds the pair's two
// cores of one period: the base core and the one half a period later. E3's
// capture at kT+T/2 holds CH1 at t and CH2 at t+T/2 (t = kT less the
// converter latency); E4's capture at kT holds CH2 at t (its late core of the
// previous period) and its capture at (k+1)T holds CH1 at t+T/2. The word
// therefore takes E4.CH2 from one E4 capture and E4.CH1 from the next.
//
// Word layout (the CML+ general image's: bytes 0 and 2 C1, 1 and 3 C2, the
// earlier sample of each channel in the low byte):
//   [7:0]   C1 at t       E3.CH1
//   [15:8]  C2 at t       E4.CH2
//   [23:16] C1 at t+T/2   E4.CH1
//   [31:24] C2 at t+T/2   E3.CH2
// In the one-channel 500 MS/s mode (quad) the relay word routes the one
// channel to all four cores (spec 06 section 5) and E4's base moves to T/4:
//
//   E3.CH1 at 0     E4.CH1 at T/4     E3.CH2 at T/2     E4.CH2 at 3T/4
//
// E4's capture at kT+3T/4 then holds CH1 at t+T/4 and CH2 at t+3T/4 of the
// same period as E3's capture at kT+T/2, and the word is four samples of
// the one channel, the earliest in the low byte:
//   [7:0] t E3.CH1   [15:8] t+T/4 E4.CH1   [23:16] t+T/2 E3.CH2   [31:24] t+3T/4 E4.CH2
//
// Codes are inverted (~code): the converters' codes fall as the voltage
// rises. Which converter latency pairs the captures is confirmed on the
// board (bring-up check B4); the pairing is this module's alone.
//
// lane: bit 8*c+b is bit b of core c, c = E3.CH1, E3.CH2, E4.CH1, E4.CH2.
// encode_enable: {E4 enc_n, E4 enc_p, E3 enc_n, E3 enc_p} (register 15
// bits 7:4, the CML+'s bits of pairs E3 and E4); a low bit holds its leg low.
// quad: register 15 bit 10, the one-channel mode (static during a run).
// TRLC-LINKS: REQ-SDS-039, REQ-SDS-058, REQ-SDS-293
module adc_dual(
 input core,enc,locked,enable,quad,input [31:0] lane,input [3:0] encode_enable,input [1:0] ch2_late,
 input snapshot_request,output reg snapshot_ack=0,
 output reg [31:0] word_data=0,output reg valid=0,output fault,
 output reg [31:0] snapshot=0,output [1:0] enc_p,enc_n
);
 assign fault=1'b0; // one word a clock, taken or dropped: nothing to overflow
 // Encode enables settle on each pair's own clock; they change only around
 // a restart, never during a capture.
 (* async_reg="true",preserve *) reg [1:0] e3_meta=0,e3_en=0;
 (* async_reg="true",preserve *) reg [1:0] e4_meta=0,e4_en=0;
 always @(posedge core)begin e3_meta<=encode_enable[1:0];e3_en<=e3_meta;end
 always @(posedge enc)begin e4_meta<=encode_enable[3:2];e4_en<=e4_meta;end
 (* async_reg="true",preserve *) reg quad_meta=0,quad_s=0;
 always @(posedge core)begin quad_meta<=quad;quad_s<=quad_meta;end
 // E3 (CML+ POS=0): enc_n high in the first half, enc_p in the second.
 ddio_out1 e3p(.outclock(core),.dh(1'b0),.dl(locked && e3_en[0]),.pad(enc_p[0]));
 ddio_out1 e3n(.outclock(core),.dh(locked && e3_en[1]),.dl(1'b0),.pad(enc_n[0]));
 // E4 (CML+ POS=1): enc_p high in the first half, enc_n in the second.
 ddio_out1 e4p(.outclock(enc),.dh(locked && e4_en[0]),.dl(1'b0),.pad(enc_p[1]));
 ddio_out1 e4n(.outclock(enc),.dh(1'b0),.dl(locked && e4_en[1]),.pad(enc_n[1]));
 wire capture3=~core,capture4=~enc;
`ifdef SPLIT_CAPTURE
 // Each core on the inverse of its own leg (SPLIT_CAPTURE, the 125 MHz
 // images): a pair's CH2 core samples half a period after its CH1 core, so
 // its outputs change half a period later, and one capture at the pair's
 // inverse clock lands where the CH2 outputs change once the round trip is
 // near a whole period (the CML+ bench board at 125 MHz: 0.26 % of the CH2
 // samples wrong on edges, the CH1 ones right). The CH2 lanes are captured
 // on the pair's base edge instead, half a period from either change; the
 // capture half a period before the CH1 capture or the one half a period
 // after it holds the CH2 sample of the word, ch2_late picking (bit 0 E3,
 // bit 1 E4; register 15 bits 11 and 12): which is the converter's latency's,
 // measured on a board as the order of a one-channel record's edges.
 (* useioff=1 *) reg [7:0] e3_ioe_lo=0,e3_ioe_hi=0;
 (* useioff=1 *) reg [7:0] e4_ioe_lo=0,e4_ioe_hi=0;
 always @(posedge capture3)e3_ioe_lo<=lane[7:0];
 always @(posedge core)e3_ioe_hi<=lane[15:8];
 always @(posedge capture4)e4_ioe_lo<=lane[23:16];
 always @(posedge enc)e4_ioe_hi<=lane[31:24];
 (* async_reg="true",preserve *) reg [1:0] late_meta=0,late_s=0;
 always @(posedge core)begin late_meta<=ch2_late;late_s<=late_meta;end
 wire [15:0] e3_ioe={e3_ioe_hi,e3_ioe_lo},e4_ioe={e4_ioe_hi,e4_ioe_lo};
`else
 (* useioff=1 *) reg [15:0] e3_ioe=0;
 (* useioff=1 *) reg [15:0] e4_ioe=0;
 always @(posedge capture3)e3_ioe<=lane[15:0];
 always @(posedge capture4)e4_ioe<=lane[31:16];
`endif
 // E4's capture passes a stage on enc's rising edge, half a period after
 // it, then the core clock: at 180 degrees the capture at kT reaches e4_mid
 // at kT+T/2 and e4_q at (k+1)T, at 90 degrees the capture at kT+3T/4
 // reaches e4_mid at (k+1)T+T/4 and e4_q at (k+2)T. Every crossing has at
 // least half a period.
 // At core edge (k+1)T, e3_q holds E3's capture at kT+T/2. One clock later
 // e3_d holds it and, at 180 degrees, e4_prev E4's capture at kT and e4_q
 // E4's at (k+1)T, whose CH1 is the late C1 sample of the same period; at
 // 90 degrees e4_q holds E4's capture at kT+3T/4, the same period's.
 reg [15:0] e4_mid=0;
 always @(posedge enc)e4_mid<=e4_ioe;
 reg [15:0] e3_q=0,e3_d=0,e4_q=0,e4_prev=0;
`ifdef SPLIT_CAPTURE
 // E3: at core edge (k+1)T e3_ioe_hi still holds the capture at kT (half a
 // period before the CH1 capture at kT+T/2): early; the capture at (k+1)T
 // reaches e3_d straight from the IOE one clock later: late. E4: e4_mid's
 // high byte holds the capture at the base edge before the CH1 capture
 // (early); the one after it reaches e4_q straight from the IOE (late),
 // crossing as e4_mid does.
 always @(posedge core)begin
  e3_q<=~e3_ioe;
  e3_d<={late_s[0] ? ~e3_ioe_hi : e3_q[15:8],e3_q[7:0]};
  e4_q<={late_s[1] ? ~e4_ioe_hi : ~e4_mid[15:8],~e4_mid[7:0]};
  e4_prev<=e4_q;
 end
`else
 always @(posedge core)begin e3_q<=~e3_ioe;e3_d<=e3_q;e4_q<=~e4_mid;e4_prev<=e4_q;end
`endif
 wire [31:0] frame=quad_s ? {e4_q[15:8],e3_d[15:8],e4_q[7:0],e3_d[7:0]} : {e3_d[15:8],e4_q[7:0],e4_prev[15:8],e3_d[7:0]};
 // Warm-up: the encode legs, converter pipeline and the capture stages
 // settle before the first word counts. Disable ends an epoch at once.
 reg [7:0] enable_s=0;
 always @(posedge core or negedge enable)
  if(!enable)enable_s<=0;else enable_s<={enable_s[6:0],1'b1};
 always @(posedge core)begin
  word_data<=frame;valid<=enable_s[7] && enable;
  if(snapshot_request!=snapshot_ack)begin snapshot<={e4_q[15:8],e4_q[7:0],e3_q[15:8],e3_q[7:0]};snapshot_ack<=snapshot_request;end
 end
endmodule
