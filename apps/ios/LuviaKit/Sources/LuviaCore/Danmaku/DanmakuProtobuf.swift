import Foundation
import zlib

public struct RawDanmakuSegmentItem: Sendable, Hashable {
    public var progressMs: Int32
    public var mode: Int32
    public var size: Int32
    public var color: UInt32
    public var text: String

    public init(progressMs: Int32 = 0, mode: Int32 = 0, size: Int32 = 0, color: UInt32 = 0, text: String = "") {
        self.progressMs = progressMs
        self.mode = mode
        self.size = size
        self.color = color
        self.text = text
    }
}

public enum DanmakuProtobufError: Error, Sendable, Equatable {
    case badTag
    case badVarint
    case truncated(field: Int)
    case missingLength(field: Int)
    case unknownWireType(field: Int, wire: Int)
    case inflateFailed(code: Int32)
}

/// Wire-format decoder for Bilibili `x/v2/dm/web/seg.so` protobuf replies.
/// Reads repeated field 1 messages by tag number rather than arrival order.
public enum DanmakuProtobuf {
    public static func parseSegments(_ data: Data) throws -> [RawDanmakuSegmentItem] {
        var result: [RawDanmakuSegmentItem] = []
        let bytes = [UInt8](data)
        var offset = 0
        while offset < bytes.count {
            let field = try nextField(bytes, offset: &offset)
            if field.number != 1 || field.wireType != 2 {
                continue
            }
            if let slice = field.payload {
                result.append(try readComment(slice))
            }
        }
        return result
    }

    /// Inflates a `deflate` HTTP body, accepting both zlib-wrapped streams and raw deflate.
    public static func decompressDeflate(_ data: Data, maxBytes: Int = 8 * 1024 * 1024) throws -> Data {
        guard !data.isEmpty else { return Data() }
        let isZlib: Bool
        if data.count >= 2 {
            let b0 = UInt16(data[data.startIndex])
            let b1 = UInt16(data[data.index(after: data.startIndex)])
            isZlib = (b0 & 0x0F) == 8 && ((b0 << 8) | b1) % 31 == 0
        } else {
            isZlib = false
        }

        var stream = z_stream()
        let windowBits: Int32 = isZlib ? MAX_WBITS : -MAX_WBITS
        let initStatus = inflateInit2_(&stream, windowBits, ZLIB_VERSION, Int32(MemoryLayout<z_stream>.size))
        guard initStatus == Z_OK else {
            throw DanmakuProtobufError.inflateFailed(code: initStatus)
        }
        defer { inflateEnd(&stream) }

        var output = Data()
        let chunkSize = 16 * 1024
        var buffer = [UInt8](repeating: 0, count: chunkSize)

        let status: Int32 = data.withUnsafeBytes { rawInput in
            guard let inputPtr = rawInput.bindMemory(to: Bytef.self).baseAddress else {
                return Z_DATA_ERROR
            }
            stream.next_in = UnsafeMutablePointer<Bytef>(mutating: inputPtr)
            stream.avail_in = uInt(data.count)

            while true {
                var reachedEnd = false
                let produced: Int = buffer.withUnsafeMutableBytes { rawOut in
                    guard let outPtr = rawOut.bindMemory(to: Bytef.self).baseAddress else {
                        return -1
                    }
                    stream.next_out = outPtr
                    stream.avail_out = uInt(chunkSize)
                    let step = inflate(&stream, Z_NO_FLUSH)
                    if step != Z_OK && step != Z_STREAM_END {
                        return Int(step) < 0 ? Int(step) : -Int(Z_DATA_ERROR)
                    }
                    if step == Z_STREAM_END {
                        reachedEnd = true
                    }
                    return chunkSize - Int(stream.avail_out)
                }
                if produced < 0 {
                    return Int32(produced)
                }
                if produced > 0 {
                    if output.count + produced > maxBytes {
                        return Z_BUF_ERROR
                    }
                    output.append(buffer, count: produced)
                }
                if reachedEnd {
                    return Z_STREAM_END
                }
                if produced == 0 && stream.avail_in == 0 {
                    return Z_STREAM_END
                }
            }
        }
        guard status == Z_STREAM_END || status == Z_OK else {
            throw DanmakuProtobufError.inflateFailed(code: status)
        }
        return output
    }

    private struct Field {
        var number: Int
        var wireType: Int
        var varint: UInt64
        var payload: ArraySlice<UInt8>?
    }

    private static func readComment(_ slice: ArraySlice<UInt8>) throws -> RawDanmakuSegmentItem {
        let bytes = Array(slice)
        var offset = 0
        var item = RawDanmakuSegmentItem()
        while offset < bytes.count {
            let field = try nextField(bytes, offset: &offset)
            if field.wireType != 0 {
                if field.number == 7 && field.wireType == 2, let payload = field.payload {
                    item.text = String(decoding: payload, as: UTF8.self)
                }
                continue
            }
            switch field.number {
            case 2:
                item.progressMs = Int32(truncatingIfNeeded: field.varint)
            case 3:
                item.mode = Int32(truncatingIfNeeded: field.varint)
            case 4:
                item.size = Int32(truncatingIfNeeded: field.varint)
            case 5:
                item.color = UInt32(truncatingIfNeeded: field.varint)
            default:
                break
            }
        }
        return item
    }

    private static func nextField(_ bytes: [UInt8], offset: inout Int) throws -> Field {
        let tag = try readVarint(bytes, offset: &offset, isTag: true)
        let fieldNumber = Int(tag >> 3)
        let wireType = Int(tag & 7)
        switch wireType {
        case 0:
            let value = try readVarint(bytes, offset: &offset, isTag: false)
            return Field(number: fieldNumber, wireType: wireType, varint: value, payload: nil)
        case 1:
            guard offset + 8 <= bytes.count else {
                throw DanmakuProtobufError.truncated(field: fieldNumber)
            }
            offset += 8
            return Field(number: fieldNumber, wireType: wireType, varint: 0, payload: nil)
        case 2:
            guard let lengthValue = try? readVarint(bytes, offset: &offset, isTag: false) else {
                throw DanmakuProtobufError.missingLength(field: fieldNumber)
            }
            guard lengthValue <= UInt64(bytes.count - offset) else {
                throw DanmakuProtobufError.truncated(field: fieldNumber)
            }
            let length = Int(lengthValue)
            let payload = bytes[offset..<(offset + length)]
            offset += length
            return Field(number: fieldNumber, wireType: wireType, varint: 0, payload: payload)
        case 5:
            guard offset + 4 <= bytes.count else {
                throw DanmakuProtobufError.truncated(field: fieldNumber)
            }
            offset += 4
            return Field(number: fieldNumber, wireType: wireType, varint: 0, payload: nil)
        default:
            throw DanmakuProtobufError.unknownWireType(field: fieldNumber, wire: wireType)
        }
    }

    private static func readVarint(_ bytes: [UInt8], offset: inout Int, isTag: Bool) throws -> UInt64 {
        var result: UInt64 = 0
        var shift: UInt64 = 0
        while offset < bytes.count {
            let byte = bytes[offset]
            offset += 1
            if shift == 63 && byte > 1 {
                throw isTag ? DanmakuProtobufError.badTag : DanmakuProtobufError.badVarint
            }
            result |= UInt64(byte & 0x7F) << shift
            if (byte & 0x80) == 0 {
                return result
            }
            shift += 7
            if shift > 63 {
                throw isTag ? DanmakuProtobufError.badTag : DanmakuProtobufError.badVarint
            }
        }
        throw isTag ? DanmakuProtobufError.badTag : DanmakuProtobufError.badVarint
    }
}
