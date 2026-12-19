// ENGMODEL-OWNER-UNIT: FU-RTL-COMMON-TESTS
// tb_adc_dual.v -- the DL+ front end (dl_frontend.v adc_dual, dl_encsel)
// against four AD9288 cores that sample a time ramp on their own encode
// legs: with both channels each word holds C1 and C2 at t and t+T/2; in the
// one-channel 500 MS/s mode (quad) four samples of one channel at t, t+T/4,
// t+T/2 and t+3T/4, the earliest in the low byte, and the next word goes on
// a quarter period later. 125 MHz encode clock.
`timescale 1ns/1ps
// TRLC-LINKS: REQ-SDS-293, REQ-SDS-058
module tb_adc_dual;
    localparam real T = 8.0;
    reg core = 0, enc180 = 0, enc90 = 0;
    always #(T/2) core = ~core;
    initial begin #(T/2); forever #(T/2) enc180 = ~enc180; end
    initial begin #(T/4); forever #(T/2) enc90 = ~enc90; end
    reg enable = 0, quad = 0;
    wire enc;
    dl_encsel sel (.enc180(enc180), .enc90(enc90), .quad(quad), .enc(enc));
    wire [31:0] lane, word, snapshot;
    wire valid, fault, ack;
    wire [1:0] enc_p, enc_n;
    adc_dual dut (.core(core), .enc(enc), .locked(1'b1), .enable(enable), .quad(quad), .lane(lane),
        .encode_enable(4'hf), .snapshot_request(1'b0), .snapshot_ack(ack), .word_data(word), .valid(valid),
        .fault(fault), .snapshot(snapshot), .enc_p(enc_p), .enc_n(enc_n));
    // The ramp: one code every 0.5 ns, so a quarter period is 4 codes.
    function [7:0] ramp(input real t); ramp = $rtoi(t * 2.0); endfunction
    // A core: samples the ramp on its leg's rising edge and puts the code
    // out (inverted, as the AD9288s' codes fall as the voltage rises) three
    // edges later, 5 ns after the edge: dl_frontend.v's pairing takes the
    // output delay between half a period and a period (bring-up check B4
    // confirms it on the board).
    reg [7:0] pipe [0:3][0:2];
    reg [7:0] out [0:3];
    integer i, k;
    initial for (i = 0; i < 4; i = i + 1) begin out[i] = 0; for (k = 0; k < 3; k = k + 1) pipe[i][k] = 0; end
    task automatic convert(input integer c);
        begin
            pipe[c][2] = pipe[c][1]; pipe[c][1] = pipe[c][0]; pipe[c][0] = ramp($realtime);
            #5 out[c] = ~pipe[c][2];
        end
    endtask
    // Leg to core as on the board (dl_frontend.v): E3 enc_n CH1, enc_p CH2;
    // E4 enc_p CH1, enc_n CH2.
    always @(posedge enc_n[0]) convert(0);
    always @(posedge enc_p[0]) convert(1);
    always @(posedge enc_p[1]) convert(2);
    always @(posedge enc_n[1]) convert(3);
    assign lane = {out[3], out[2], out[1], out[0]};
    integer errors = 0, words = 0;
    task check(input cond, input [8*64-1:0] msg); begin if (!cond) begin errors = errors + 1; $display("FAIL: %0s", msg); end end endtask
    // diff is b - a in 8 bits (the ramp wraps).
    function [7:0] diff(input [7:0] b, input [7:0] a); diff = b - a; endfunction
    reg [31:0] prev;
    reg have;
    // run takes 40 words in one mode; step is the code difference between
    // successive bytes of one channel.
    task run(input q);
        integer n, bad_in, bad_across;
        reg [7:0] d;
        begin
            enable = 0; quad = q; repeat (8) @(posedge core);
            enable = 1; have = 0; n = 0; bad_in = 0; bad_across = 0;
            while (n < 40) begin
                @(posedge core); #0.1;
                if (valid) begin
                    if (q) begin
                        if (diff(word[15:8], word[7:0]) != 4 || diff(word[23:16], word[15:8]) != 4 || diff(word[31:24], word[23:16]) != 4) bad_in = bad_in + 1;
                        d = diff(word[7:0], prev[31:24]);
                        if (have && d != 4) bad_across = bad_across + 1;
                    end else begin
                        // C1 and C2 at the same instants, half a period apart
                        if (word[15:8] != word[7:0] || word[31:24] != word[23:16] || diff(word[23:16], word[7:0]) != 8) bad_in = bad_in + 1;
                        d = diff(word[7:0], prev[23:16]);
                        if (have && d != 8) bad_across = bad_across + 1;
                    end
                    if (n < 2 && bad_in + bad_across > 0) $display("  word %h", word);
                    prev = word; have = 1; n = n + 1; words = words + 1;
                end
            end
            check(bad_in == 0, q ? "quad: the four bytes are a quarter period apart" : "dual: C1 and C2 at t and t+T/2");
            check(bad_across == 0, q ? "quad: each word follows the last" : "dual: each word follows the last");
        end
    endtask
    initial begin
        repeat (4) @(posedge core);
        run(0);
        run(1);
        run(0);
        check(fault == 0, "no fault");
        if (errors == 0) $display("PASS tb_adc_dual (%0d words)", words); else $display("FAIL tb_adc_dual: %0d errors", errors);
        $finish;
    end
endmodule
