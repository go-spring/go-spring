namespace go nums

struct CountRequest {
    1: required i32 n
}

struct Number {
    1: required i32 value
}

struct SumResponse {
    1: required i32 sum
    2: required i32 count
}

struct Line {
    1: required string text
    2: required string speaker
}

// Kitex thrift streaming is declared with the streaming.mode annotation on a
// method, not with a stream keyword. -streamx makes the generator emit the
// streamx client/server shape over the TTHeaderStreaming protocol.
service Numbers {
    Number Count(1: CountRequest req) (streaming.mode="server"),
    SumResponse Sum(1: Number n) (streaming.mode="client"),
    Line Talk(1: Line line) (streaming.mode="bidirectional"),
}
