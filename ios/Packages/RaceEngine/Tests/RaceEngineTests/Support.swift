import Foundation

@testable import RaceEngine

/// Any JSON value, for reading the shared vectors and comparing against their `expected` blocks.
enum JSONValue: Codable, Equatable, Sendable {
    case null
    case bool(Bool)
    case number(Double)
    case string(String)
    case array([JSONValue])
    case object([String: JSONValue])

    init(from decoder: any Decoder) throws {
        let c = try decoder.singleValueContainer()
        if c.decodeNil() {
            self = .null
        } else if let v = try? c.decode(Bool.self) {
            self = .bool(v)
        } else if let v = try? c.decode(Double.self) {
            self = .number(v)
        } else if let v = try? c.decode(String.self) {
            self = .string(v)
        } else if let v = try? c.decode([JSONValue].self) {
            self = .array(v)
        } else {
            self = .object(try c.decode([String: JSONValue].self))
        }
    }

    func encode(to encoder: any Encoder) throws {
        var c = encoder.singleValueContainer()
        switch self {
        case .null: try c.encodeNil()
        case .bool(let v): try c.encode(v)
        case .number(let v): try c.encode(v)
        case .string(let v): try c.encode(v)
        case .array(let v): try c.encode(v)
        case .object(let v): try c.encode(v)
        }
    }

    subscript(key: String) -> JSONValue {
        if case .object(let fields) = self { return fields[key] ?? .null }
        return .null
    }

    var items: [JSONValue] {
        if case .array(let items) = self { return items }
        return []
    }

    var fields: [String: JSONValue] {
        if case .object(let fields) = self { return fields }
        return [:]
    }

    var string: String {
        if case .string(let v) = self { return v }
        return ""
    }

    var double: Double? {
        if case .number(let v) = self { return v }
        return nil
    }

    var bool: Bool {
        if case .bool(let v) = self { return v }
        return false
    }

    var point: Point { Point(lat: self["lat"].double ?? 0, lng: self["lng"].double ?? 0) }

    /// The value as JSON text, for decoding into a typed model.
    func data() throws -> Data { try JSONEncoder().encode(self) }

    static func int(_ v: some BinaryInteger) -> JSONValue { .number(Double(v)) }
}

/// The shared cross-platform vectors in `contracts/examples` (CLAUDE.md §6).
enum Vectors {
    /// The repository root: this file is ios/Packages/RaceEngine/Tests/RaceEngineTests/Support.swift.
    static let repository: URL = {
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<6 { url.deleteLastPathComponent() }
        return url
    }()

    static func data(_ path: String) throws -> Data {
        try Data(contentsOf: repository.appendingPathComponent(path))
    }

    static func example(_ name: String) throws -> JSONValue {
        try JSONDecoder().decode(JSONValue.self, from: data("contracts/examples/\(name)"))
    }
}
