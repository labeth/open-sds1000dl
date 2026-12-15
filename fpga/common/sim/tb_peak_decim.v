// ENGMODEL-OWNER-UNIT: FU-RTL-ACQ-TESTS
`timescale 1ns/1ps
// pick_decim's peak mode: each bucket of 2^log raw words gives each
// channel's minimum then maximum over both samples of every word in it, as
// unsigned Q8.8 {C2, C1} with the fraction 0 (the maximum's C1 fraction 1,
// its mark), the first bucket from the first word, a lone extreme in
// either sample of any word kept, the raw words' valid gapped or not; with
// peak low the same instance picks as before.
// TRLC-LINKS: REQ-SDS-040
module tb_peak_decim;
 reg core=0;always #2 core=~core;
 reg enable=0,raw_valid=0,peak=1;reg [4:0] log=4;reg [31:0] raw=0;
 wire [31:0] data;wire valid,fault;
 pick_decim #(.PEAK(1)) dut(.core(core),.packclk(1'b0),.clk100(1'b0),.enable(enable),.decim_log(log),.raw(raw),.raw_valid(raw_valid),
  .data(data),.valid(valid),.fault(fault),.peak(peak));
 integer got=0,errors=0,want_n=0;
 reg [31:0] want[0:255];
 // word w's four samples: C1 at t, C2 at t, C1 at t+T/2, C2 at t+T/2,
 // mid-scale with a spike every 37th word in one of them
 function [31:0] word(input integer w);
  reg [7:0] a,b,c,d;
  begin
   a=8'd100+w%5;b=8'd150-w%7;c=8'd101+w%3;d=8'd149-w%4;
   case(w%37)
    3:a=8'd10+w%11;
    9:c=8'd240-w%13;
    17:b=8'd2+w%7;
    29:d=8'd250-w%5;
    default:;
   endcase
   word={d,c,b,a};
  end
 endfunction
 always @(posedge core)if(valid)begin
  if(got>=want_n || data!==want[got])begin errors=errors+1;$display("FAIL out %0d: %h want %h",got,data,want[got]);end
  got=got+1;
 end
 task expect_buckets(input [4:0] l,input integer buckets);
  integer k,w;reg [7:0] mn1,mx1,mn2,mx2;reg [31:0] x;
  begin
   for(k=0;k<buckets;k=k+1)begin
    mn1=255;mx1=0;mn2=255;mx2=0;
    for(w=k<<l;w<(k+1)<<l;w=w+1)begin
     x=word(w);
     if(x[7:0]<mn1)mn1=x[7:0];if(x[7:0]>mx1)mx1=x[7:0];
     if(x[23:16]<mn1)mn1=x[23:16];if(x[23:16]>mx1)mx1=x[23:16];
     if(x[15:8]<mn2)mn2=x[15:8];if(x[15:8]>mx2)mx2=x[15:8];
     if(x[31:24]<mn2)mn2=x[31:24];if(x[31:24]>mx2)mx2=x[31:24];
    end
    want[2*k]={mn2,8'd0,mn1,8'd0};want[2*k+1]={mx2,8'd0,mx1,8'd1};
   end
  end
 endtask
 // feed words [0, words), the valid gapped if asked; the buckets that end
 // within them (the word after the last one ends the last)
 task run(input [4:0] l,input integer buckets,input gapped,input pk);
  integer w,k;reg [31:0] x;
  begin
   @(negedge core);enable=0;log=l;peak=pk;repeat(4)@(negedge core);
   got=0;
   if(pk)begin want_n=2*buckets;expect_buckets(l,buckets);end
   else begin want_n=2*buckets+1;for(k=0;k<want_n;k=k+1)begin x=word(k<<(l-1));want[k]={x[15:8],8'd0,x[7:0],8'd0};end end
   enable=1;repeat(3)@(negedge core);
   for(w=0;w<(buckets<<l)+1;w=w+1)begin
    if(gapped && w%3==1)begin raw_valid=0;@(negedge core);end
    raw=word(w);raw_valid=1;@(negedge core);
   end
   raw_valid=0;repeat(10)@(negedge core);
   if(got!=want_n)begin errors=errors+1;$display("FAIL log %0d peak %0d: %0d outputs, want %0d",l,pk,got,want_n);end
  end
 endtask
 initial begin
  run(4,12,0,1);run(4,8,1,1);run(5,6,1,1);run(11,2,0,1);run(4,6,0,0);run(5,3,1,0);run(4,5,0,1);
  if(errors==0)$display("PASS peak_decim");else $display("FAIL peak_decim %0d",errors);
  $finish;
 end
endmodule
