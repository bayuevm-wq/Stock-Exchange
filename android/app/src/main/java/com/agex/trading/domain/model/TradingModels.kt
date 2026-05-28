package com.agex.trading.domain.model

data class User(
    val id: Long,
    val username: String,
    val balance: Double
)

data class Order(
    val id: String,
    val userId: Long,
    val symbol: String,
    val side: String, // BUY, SELL
    val type: String, // LIMIT, MARKET, STOP
    val price: Double,
    val quantity: Double,
    val filledQuantity: Double,
    val stopPrice: Double?,
    val status: String, // PENDING, PARTIALLY_FILLED, FILLED, CANCELLED, REJECTED
    val createdAt: String
)

data class Trade(
    val id: String,
    val buyerId: Long,
    val sellerId: Long,
    val symbol: String,
    val price: Double,
    val quantity: Double,
    val buyerOrderId: String,
    val sellerOrderId: String,
    val executedAt: String
)

data class Position(
    val userId: Long,
    val symbol: String,
    val quantity: Double,
    val averageEntryPrice: Double,
    val realizedPnL: Double,
    val unrealizedPnL: Double
)

data class Ticker(
    val symbol: String,
    val lastPrice: Double,
    val priceChange: Double,
    val percentChange: Double,
    val high: Double,
    val low: Double,
    val volume: Double,
    val timestamp: String
)

data class PriceLevel(
    val price: Double,
    val quantity: Double,
    val ordersCount: Int
)

data class OrderBook(
    val symbol: String,
    val bids: List<PriceLevel>,
    val asks: List<PriceLevel>,
    val timestamp: String
)

data class LeaderboardEntry(
    val userId: Long,
    val username: String,
    val balance: Double,
    val portfolioValue: Double,
    val totalEquity: Double,
    val realizedPnL: Double,
    val unrealizedPnL: Double
)
