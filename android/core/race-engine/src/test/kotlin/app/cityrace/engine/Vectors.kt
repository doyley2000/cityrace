package app.cityrace.engine

import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.double
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long

/** The shared cross-platform vectors in `contracts/examples` (CLAUDE.md §6). */
internal object Vectors {
    private val contracts = File(System.getProperty("cityrace.contracts") ?: "../../../contracts")

    fun text(path: String): String = File(contracts, path).readText()

    fun example(name: String): JsonObject = Json.parseToJsonElement(text("examples/$name")).jsonObject
}

internal fun JsonObject.obj(key: String): JsonObject = getValue(key).jsonObject

internal fun JsonObject.list(key: String): JsonArray = getValue(key).jsonArray

internal fun JsonObject.objects(key: String): List<JsonObject> = list(key).map { it.jsonObject }

internal fun JsonObject.string(key: String): String = getValue(key).jsonPrimitive.content

internal fun JsonObject.double(key: String): Double = getValue(key).jsonPrimitive.double

internal fun JsonObject.long(key: String): Long = getValue(key).jsonPrimitive.long

internal fun JsonObject.bool(key: String): Boolean = getValue(key).jsonPrimitive.boolean

internal fun JsonObject.nullableDouble(key: String): Double? = get(key).takeUnless { it == null || it is JsonNull }?.jsonPrimitive?.double

internal fun JsonObject.point(): Point = Point(double("lat"), double("lng"))

internal fun JsonElement.text(): String = toString()
