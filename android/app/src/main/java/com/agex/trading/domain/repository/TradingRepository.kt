package com.agex.trading.domain.repository

import com.agex.trading.domain.model.LeaderboardEntry
import com.agex.trading.domain.model.Order
import com.agex.trading.domain.model.OrderBook
import com.agex.trading.domain.model.Position
import com.agex.trading.domain.model.Ticker
import com.agex.trading.domain.model.Trade
import kotlinx.coroutines.flow.Flow

interface TradingRepository {
    
    // Auth REST APIs
    suspend fun login(username: String, password: String): Result<String>
    suspend fun register(username: String, password: String): Result<Unit>

    // Trading REST APIs
    suspend fun placeOrder(
        symbol: String,
        side: String,
        type: String,
        price: Double,
        quantity: Double,
        stopPrice: Double
    ): Result<Order>
    
    suspend fun cancelOrder(symbol: String, id: String): Result<Unit>
    suspend fun getPortfolio(): Result<Pair<Double, List<Position>>>
    suspend fun getOpenOrders(): Result<List<Order>>
    suspend fun getLeaderboard(): Result<List<LeaderboardEntry>>

    // Reactive WebSocket Streams
    fun getTickerFlow(symbol: String): Flow<Ticker>
    fun getOrderBookFlow(symbol: String): Flow<OrderBook>
    fun getRecentTradesFlow(symbol: String): Flow<List<Trade>>
    
    // Helper to control WebSocket connection
    fun connectWebSocket(token: String?)
    fun disconnectWebSocket()
    fun observeWebSocketStatus(): Flow<Boolean>
}
