// ENGMODEL-OWNER-UNIT: FU-RTL-COMMON-TESTS
// tb_adc_dual_split.v -- the DL+ front end with each core captured on its
// own leg (SPLIT_CAPTURE, the 125 MHz images) against four AD9288 cores at
// 125 MHz, for converter output delays from about half a period to two
// periods (the model's output follows each edge by the delay, edges
// overlapping): with one of the four CH2
// alignments (register 15 bits 11 and 12) each word holds C1 and C2 at t and
// t+T/2, or in the one-channel mode four samples a quarter period apart, and
// the same alignment serves both modes. It prints the alignment each delay
// takes: the board's is the one whose records keep their order.
`timescale 1ns/1ps
`define SPLIT_CAPTURE
// TRLC-LINKS: REQ-SDS-293, REQ-SDS-058
module tb_adc_dual_split;
    localparam real T = 8.0;
    reg core = 0, enc180 = 0, enc90 = 0;
    always #(T/2) core = ~core;
    initial begin #(T/2); forever #(T/2) enc180 = ~enc180; end
    initial begin #(T/4); forever #(T/2) enc90 = ~enc90; end
    reg enable = 0, quad = 0;
    reg [1:0] late = 0;
    wire enc;
    dl_encsel sel (.enc180(enc180), .enc90(enc90), .quad(quad), .enc(enc));
    wire [31:0] lane, word, snapshot;
    wire valid, fault, ack;
    wire [1:0] enc_p, enc_n;
    adc_dual dut (.core(core), .enc(enc), .locked(1'b1), .enable(enable), .quad(quad), .lane(lane),
        .encode_enable(4'hf), .ch2_late(late), .snapshot_request(1'b0), .snapshot_ack(ack), .word_data(word),
        .valid(valid), .fault(fault), .snapshot(snapshot), .enc_p(enc_p), .enc_n(enc_n));
    function [7:0] ramp(input real t); ramp = $rtoi(t * 2.0); endfunction
    real tpd = 5.0;
    reg [7:0] pipe [0:3][0:2];
    reg [7:0] out [0:3];
    integer i, k;
    initial for (i = 0; i < 4; i = i + 1) begin out[i] = 0; for (k = 0; k < 3; k = k + 1) pipe[i][k] = 0; end
    task automatic convert(input integer c);
        reg [7:0] v;
        begin
            pipe[c][2] = pipe[c][1]; pipe[c][1] = pipe[c][0]; pipe[c][0] = ramp($realtime);
            v = ~pipe[c][2];
            out[c] <= #(tpd) v;
        end
    endtask
    always @(posedge enc_n[0]) convert(0);
    always @(posedge enc_p[0]) convert(1);
    always @(posedge enc_p[1]) convert(2);
    always @(posedge enc_n[1]) convert(3);
    assign lane = {out[3], out[2], out[1], out[0]};
    integer errors = 0;
    function [7:0] diff(input [7:0] b, input [7:0] a); diff = b - a; endfunction
    reg [31:0] prev;
    reg have;
    // ok: 40 words in mode q keep their order
    task run(input q, output ok);
        integer n, bad;
        reg [7:0] d;
        begin
            enable = 0; quad = q; repeat (8) @(posedge core);
            enable = 1; have = 0; n = 0; bad = 0;
            while (n < 40) begin
                @(posedge core); #0.1;
                if (valid) begin
                    if (q) begin
                        if (diff(word[15:8], word[7:0]) != 4 || diff(word[23:16], word[15:8]) != 4 || diff(word[31:24], word[23:16]) != 4) bad = bad + 1;
                        if (have && diff(word[7:0], prev[31:24]) != 4) bad = bad + 1;
                    end else begin
                        if (word[15:8] != word[7:0] || word[31:24] != word[23:16] || diff(word[23:16], word[7:0]) != 8) bad = bad + 1;
                        if (have && diff(word[7:0], prev[23:16]) != 8) bad = bad + 1;
                    end
                    prev = word; have = 1; n = n + 1;
                end
            end
            ok = bad == 0;
        end
    endtask
    integer di, li, found;
    reg okd, okq;
    real delays [0:4];
    initial begin
        delays[0] = 4.5; delays[1] = 6.0; delays[2] = 7.8; delays[3] = 11.0; delays[4] = 15.0;
        repeat (4) @(posedge core);
        for (di = 0; di < 5; di = di + 1) begin
            tpd = delays[di]; found = 0;
            for (li = 0; li < 4; li = li + 1) begin
                late = li;
                run(0, okd); run(1, okq);
                if (okd && okq) begin
                    $display("  output delay %.1f ns: ch2_late %b keeps both modes in order", tpd, late);
                    found = found + 1;
                end
            end
            if (found != 1) begin
                errors = errors + 1;
                $display("FAIL: output delay %.1f ns: %0d alignments keep both modes in order, want one", tpd, found);
            end
        end
        if (fault != 0) begin errors = errors + 1; $display("FAIL: fault"); end
        if (errors == 0) $display("PASS tb_adc_dual_split"); else $display("FAIL tb_adc_dual_split: %0d errors", errors);
        $finish;
    end
endmodule
