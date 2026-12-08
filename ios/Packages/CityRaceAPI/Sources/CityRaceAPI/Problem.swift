import Foundation

/// RFC 9457 problem, the body of every error response (api.yaml `Problem`).
public struct Problem: Codable, Sendable, Equatable, Error {
    public let type: String
    public let title: String
    public let status: Int
    /// Stable machine-readable code, for example `not_found`. Switch on this, never on `title`.
    public let code: String
    public let detail: String?
    public let instance: String?
    public let requestID: String?

    enum CodingKeys: String, CodingKey {
        case type, title, status, code, detail, instance
        case requestID = "request_id"
    }

    public init(from decoder: any Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        type = try values.decodeIfPresent(String.self, forKey: .type) ?? "about:blank"
        title = try values.decode(String.self, forKey: .title)
        status = try values.decode(Int.self, forKey: .status)
        code = try values.decode(String.self, forKey: .code)
        detail = try values.decodeIfPresent(String.self, forKey: .detail)
        instance = try values.decodeIfPresent(String.self, forKey: .instance)
        requestID = try values.decodeIfPresent(String.self, forKey: .requestID)
    }
}

/// JSON as the API speaks it: snake_case names are spelled out per field and timestamps are RFC 3339 UTC.
public enum CityRaceJSON {
    public static func decoder() -> JSONDecoder {
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .iso8601
        return decoder
    }

    public static func encoder() -> JSONEncoder {
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .iso8601
        encoder.outputFormatting = [.sortedKeys]
        return encoder
    }
}
