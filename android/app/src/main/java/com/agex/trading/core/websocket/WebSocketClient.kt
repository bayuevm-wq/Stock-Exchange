package com.agex.trading.core.websocket

import android.util.Log
import com.google.gson.Gson
import com.google.gson.reflect.TypeToken
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import javax.inject.Inject
import javax.inject.Singleton

@Singleton
class WebSocketClient @Inject constructor(
    private val client: OkHttpClient,
    private val gson: Gson
) {
    private val scope = CoroutineScope(Dispatchers.IO)
    private var webSocket: WebSocket? = null
    
    private val _isConnected = MutableStateFlow(false)
    val isConnected: StateFlow<Boolean> = _isConnected

    // Outgoing parsed event flows
    val tickerFlow = MutableSharedFlow<Map<String, Any>>(extraBufferCapacity = 100)
    val orderBookFlow = MutableSharedFlow<Map<String, Any>>(extraBufferCapacity = 100)
    val tradeFlow = MutableSharedFlow<Map<String, Any>>(extraBufferCapacity = 100)
    val positionFlow = MutableSharedFlow<Map<String, Any>>(extraBufferCapacity = 100)

    private var currentToken: String? = null
    private var isReconnecting = false

    fun connect(token: String?) {
        currentToken = token
        val wsUrl = "ws://10.0.2.2:8080/ws" + if (token != null) "?token=$token" else ""
        Log.d("AGEX_WS", "Connecting to: $wsUrl")

        val request = Request.Builder()
            .url(wsUrl)
            .build()

        webSocket = client.newWebSocket(request, object : WebSocketListener() {
            override fun onOpen(webSocket: WebSocket, response: Response) {
                Log.d("AGEX_WS", "Connection Opened")
                _isConnected.value = true
                isReconnecting = false
                
                // Automatically subscribe to core stocks
                val symbols = listOf("AAPL", "MSFT", "GOOG", "AMZN", "TSLA")
                symbols.forEach { sym ->
                    subscribeSymbol(sym)
                }

                if (token != null) {
                    subscribeTopic("user.orders")
                    subscribeTopic("user.positions")
                }
            }

            override fun onMessage(webSocket: WebSocket, text: String) {
                try {
                    val mapType = object : TypeToken<Map<String, Any>>() {}.type
                    val message: Map<String, Any> = gson.fromJson(text, mapType)
                    val topic = message["topic"] as? String ?: return
                    val topicName = topic.split(":").firstOrNull() ?: return
                    val data = message["data"] as? Map<String, Any> ?: return

                    scope.launch {
                        when (topicName) {
                            "market.ticker" -> tickerFlow.emit(data)
                            "market.orderbook" -> orderBookFlow.emit(data)
                            "market.trades" -> tradeFlow.emit(data)
                            "user.positions" -> positionFlow.emit(data)
                        }
                    }
                } catch (e: Exception) {
                    Log.e("AGEX_WS", "Error parsing WebSocket message", e)
                }
            }

            override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                Log.d("AGEX_WS", "Connection Closing: $reason")
            }

            override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                Log.d("AGEX_WS", "Connection Closed: $reason")
                _isConnected.value = false
                triggerReconnection()
            }

            override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                Log.e("AGEX_WS", "Connection Failure", t)
                _isConnected.value = false
                triggerReconnection()
            }
        })
    }

    private fun triggerReconnection() {
        if (isReconnecting) return
        isReconnecting = true
        scope.launch {
            delay(2000) // Reconnect delay
            Log.d("AGEX_WS", "Attempting reconnection...")
            connect(currentToken)
        }
    }

    fun subscribeTopic(topic: String) {
        val msg = mapOf("action" to "subscribe", "topic" to topic)
        webSocket?.send(gson.toJson(msg))
    }

    fun unsubscribeTopic(topic: String) {
        val msg = mapOf("action" to "unsubscribe", "topic" to topic)
        webSocket?.send(gson.toJson(msg))
    }

    private fun subscribeSymbol(symbol: String) {
        subscribeTopic("market.ticker:$symbol")
        subscribeTopic("market.orderbook:$symbol")
        subscribeTopic("market.trades:$symbol")
        subscribeTopic("market.candles:$symbol")
    }

    fun close() {
        webSocket?.close(1000, "App closed")
        webSocket = null
        _isConnected.value = false
    }
}
