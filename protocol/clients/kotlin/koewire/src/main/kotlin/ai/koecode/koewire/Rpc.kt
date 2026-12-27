// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

package ai.koecode.koewire

/**
 * An rpc method of the KoeWire schema (schema/koewire/rpc/<method>.json), with its typed
 * params and result. The generated `RpcMethods.EngineInfo`… implement it.
 */
interface RpcMethod<P : KoeValueConvertible, R : KoeValueConvertible> {
    /** The wire name, `engine.info`. */
    val name: String

    /** Reads the params of a call. */
    fun params(value: KoeValue): P

    /** Reads the result of a successful call. */
    fun result(value: KoeValue): R
}

/** An rpc_result that carries an error, thrown by [result]. */
class RpcException(val error: RpcError) : Exception("rpc error ${error.code.rawValue}: ${error.message}")

/** The rpc that calls [method]. */
fun <P : KoeValueConvertible> Rpc.Companion.call(id: String, method: RpcMethod<P, *>, params: P): Rpc =
    Rpc(id = id, method = method.name, params = params.toValue().asMap ?: emptyMap())

/** The params of an rpc that calls [method]. */
fun <P : KoeValueConvertible> Rpc.params(method: RpcMethod<P, *>): P = method.params(KoeValue.Obj(params ?: emptyMap()))

/** The successful rpc_result of [method]. */
fun <R : KoeValueConvertible> RpcResult.Companion.success(id: String, method: RpcMethod<*, R>, result: R): RpcResult =
    RpcResult(id = id, result = result.toValue().asMap ?: emptyMap())

/** The rpc_result that answers call [id] with an error. */
fun RpcResult.Companion.failure(id: String, code: RpcErrorCode, message: String): RpcResult =
    RpcResult(id = id, error = RpcError(code = code, message = message))

/** The result of [method]; an error result is thrown as [RpcException]. */
fun <R : KoeValueConvertible> RpcResult.result(method: RpcMethod<*, R>): R {
    error?.let { throw RpcException(it) }
    return method.result(KoeValue.Obj(result ?: emptyMap()))
}
