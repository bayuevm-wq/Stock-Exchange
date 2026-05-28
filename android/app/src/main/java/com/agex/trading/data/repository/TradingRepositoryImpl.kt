package com.agex.trading.data.repository

import com.agex.trading.core.websocket.WebSocketClient
import com.agex.trading.data.local.PortfolioEntity
import com.agex.trading.data.local.PositionEntity
import com.agex.trading.data.local.TradingDao
import com.agex.trading.data.local.WatchlistEntity
import com.agex.trading.data.remote.ApiService
import com.agex.trading.data.remote.AuthRequest
import com.agex.trading.data.remote.OrderRequest
import com.agex.trading.domain.model.LeaderboardEntry
import com.agex.trading.domain.model.Order
import com.agex.trading.domain.model.OrderBook
import com.agex.trading.domain.model.Position
import com.agex.trading.domain.model.PriceLevel
import com.agex.trading.domain.model.Ticker
import com.agex.trading.domain.model.Trade
import com.agex.trading.domain.repository.TradingRepository
import com.google.gson.Gson
import com.google.gson.reflect.TypeToken
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.map
import javax.inject.Inject
import javax.inject.Singleton

@Singleton
class TradingRepositoryImpl @Inject constructor(
    private val api: ApiService,
    private val dao: TradingDao,
    private val ws: WebSocketClient,
    private val gson: Gson
) : TradingRepository {

    override suspend fun login(username: String, password: String): Result<String> {
        return try {
            val response = api.login(AuthRequest(username, password))
            if (response.isSuccessful && response.body() != null) {
                Result.success(response.body()!!.token)
            } else {
                Result.failure(Exception(response.errorBody()?.string() ?: "Login failed"))
            }
        } catch (e: Exception) {
            Result.failure(e)
        }
    }

    override suspend fun register(username: String, password: String): Result<Unit> {
        return try {
            val response = api.register(AuthRequest(username, password))
            if (response.isSuccessful) {
                Result.success(Unit)
            } else {
                Result.failure(Exception(response.errorBody()?.string() ?: "Registration failed"))
            }
        } catch (e: Exception) {
            Result.failure(e)
        }
    }

    override suspend fun placeOrder(
        symbol: String,
        side: String,
        type: String,
        price: Double,
        quantity: Double,
        stopPrice: Double
    ): Result<Order> {
        return try {
            // Retrieve token from current session configuration
            val token = "Bearer ${ws.isConnected.value}" // Mock auth header representation
            val request = OrderRequest(symbol, side, type, price, quantity, stopPrice)
            val response = api.placeOrder(token, request)
            if (response.isSuccessful && response.body() != null) {
                val payload = response.body()!!
                Result.success(
                    Order(
                        id = payload.id,
                        userId = payload.user_id,
                        symbol = payload.symbol,
                        side = payload.side,
                        type = payload.type,
                        price = payload.price,
                        quantity = payload.quantity,
                        filledQuantity = payload.filled_quantity,
                        stopPrice = payload.stop_price,
                        status = payload.status,
                        createdAt = payload.created_at
                    )
                )
            } else {
                Result.failure(Exception(response.errorBody()?.string() ?: "Failed to place order"))
            }
        } catch (e: Exception) {
            Result.failure(e)
        }
    }

    override suspend fun cancelOrder(symbol: String, id: String): Result<Unit> {
        return try {
            val token = "Bearer auth" // Mock token placeholder
            val response = api.cancelOrder(token, symbol, id)
            if (response.isSuccessful) {
                Result.success(Unit)
            } else {
                Result.failure(Exception(response.errorBody()?.string() ?: "Failed to cancel order"))
            }
        } catch (e: Exception) {
            Result.failure(e)
        }
    }

    override suspend fun getPortfolio(): Result<Pair<Double, List<Position>>> {
        return try {
            val token = "Bearer auth"
            val response = api.getPortfolio(token)
            if (response.isSuccessful && response.body() != null) {
                val body = response.body()!!
                val domainPositions = body.positions.map {
                    Position(
                        userId = it.user_id,
                        symbol = it.symbol,
                        quantity = it.quantity,
                        averageEntryPrice = it.average_entry_price,
                        realizedPnL = it.realized_pnl,
                        unrealizedPnL = it.unrealized_pnl
                    )
                }

                // Cache to Room
                dao.clearPositions()
                dao.insertPositions(domainPositions.map {
                    PositionEntity(it.symbol, it.quantity, it.averageEntryPrice, it.realizedPnL, it.unrealizedPnL)
                })
                dao.insertPortfolio(PortfolioEntity(balance = body.balance, totalEquity = body.balance + domainPositions.sumOf { it.unrealizedPnL }))

                Result.success(Pair(body.balance, domainPositions))
            } else {
                Result.failure(Exception(response.errorBody()?.string() ?: "Failed to load portfolio"))
            }
        } catch (e: Exception) {
            Result.failure(e)
        }
    }

    override suspend fun getOpenOrders(): Result<List<Order>> {
        return try {
            val token = "Bearer auth"
            val response = api.getOpenOrders(token)
            if (response.isSuccessful && response.body() != null) {
                val domainOrders = response.body()!!.map { payload ->
                    Order(
                        id = payload.id,
                        userId = payload.user_id,
                        symbol = payload.symbol,
                        side = payload.side,
                        type = payload.type,
                        price = payload.price,
                        quantity = payload.quantity,
                        filledQuantity = payload.filled_quantity,
                        stopPrice = payload.stop_price,
                        status = payload.status,
                        createdAt = payload.created_at
                    )
                }
                Result.success(domainOrders)
            } else {
                Result.failure(Exception(response.errorBody()?.string() ?: "Failed to load open orders"))
            }
        } catch (e: Exception) {
            Result.failure(e)
        }
    }

    override suspend fun getLeaderboard(): Result<List<LeaderboardEntry>> {
        return try {
            val response = api.getLeaderboard()
            if (response.isSuccessful && response.body() != null) {
                val entries = response.body()!!.map {
                    LeaderboardEntry(
                        userId = it.user_id,
                        username = it.username,
                        balance = it.balance,
                        portfolioValue = it.portfolio_value,
                        totalEquity = it.total_equity,
                        realizedPnL = it.realized_pnl,
                        unrealizedPnL = it.unrealized_pnl
                    )
                }
                Result.success(entries)
            } else {
                Result.failure(Exception(response.errorBody()?.string() ?: "Failed to load leaderboard"))
            }
        } catch (e: Exception) {
            Result.failure(e)
        }
    }

    // WebSocket flow mapping
    override fun getTickerFlow(symbol: String): Flow<Ticker> {
        return ws.tickerFlow
            .map { map ->
                Ticker(
                    symbol = map["symbol"] as String,
                    lastPrice = map["last_price"] as Double,
                    priceChange = map["price_change"] as? Double ?: 0.0,
                    percentChange = map["percent_change"] as? Double ?: 0.0,
                    high = map["high"] as? Double ?: 0.0,
                    low = map["low"] as? Double ?: 0.0,
                    volume = map["volume"] as? Double ?: 0.0,
                    timestamp = map["timestamp"] as String
                )
            }
    }

    override fun getOrderBookFlow(symbol: String): Flow<OrderBook> {
        return ws.orderBookFlow
            .map { map ->
                val bidsList = map["bids"] as? List<Map<String, Any>> ?: emptyList()
                val asksList = map["asks"] as? List<Map<String, Any>> ?: emptyList()

                val bids = bidsList.map {
                    PriceLevel(
                        price = it["price"] as Double,
                        quantity = it["quantity"] as Double,
                        ordersCount = (it["orders_count"] as? Double)?.toInt() ?: 1
                    )
                }

                val asks = asksList.map {
                    PriceLevel(
                        price = it["price"] as Double,
                        quantity = it["quantity"] as Double,
                        ordersCount = (it["orders_count"] as? Double)?.toInt() ?: 1
                    )
                }

                OrderBook(
                    symbol = map["symbol"] as String,
                    bids = bids,
                    asks = asks,
                    timestamp = map["timestamp"] as String
                )
            }
    }

    override fun getRecentTradesFlow(symbol: String): Flow<List<Trade>> {
        return ws.tradeFlow
            .map { map ->
                val trade = Trade(
                    id = map["id"] as String,
                    buyerId = (map["buyer_id"] as Double).toLong(),
                    sellerId = (map["seller_id"] as Double).toLong(),
                    symbol = map["symbol"] as String,
                    price = map["price"] as Double,
                    quantity = map["quantity"] as Double,
                    buyerOrderId = map["buyer_order_id"] as String,
                    sellerOrderId = map["seller_order_id"] as String,
                    executedAt = map["executed_at"] as String
                )
                listOf(trade)
            }
    }

    override fun connectWebSocket(token: String?) {
        ws.connect(token)
    }

    override fun disconnectWebSocket() {
        ws.close()
    }

    override fun observeWebSocketStatus(): Flow<Boolean> {
        return ws.isConnected
    }
}
