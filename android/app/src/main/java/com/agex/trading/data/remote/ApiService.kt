package com.agex.trading.data.remote

import retrofit2.Response
import retrofit2.http.Body
import retrofit2.http.DELETE
import retrofit2.http.GET
import retrofit2.http.Header
import retrofit2.http.POST
import retrofit2.http.Path

// API request bodies
data class AuthRequest(val username: String, val password: String)
data class AuthResponse(val status: String, val token: String, val user: UserPayload)
data class UserPayload(val id: Long, val username: String, val balance: Double)

data class OrderRequest(
    val symbol: String,
    val side: String,
    val type: String,
    val price: Double,
    val quantity: Double,
    val stop_price: Double
)

data class OrderPayload(
    val id: String,
    val user_id: Long,
    val symbol: String,
    val side: String,
    val type: String,
    val price: Double,
    val quantity: Double,
    val filled_quantity: Double,
    val stop_price: Double?,
    val status: String,
    val created_at: String
)

data class PositionPayload(
    val user_id: Long,
    val symbol: String,
    val quantity: Double,
    val average_entry_price: Double,
    val realized_pnl: Double,
    val unrealized_pnl: Double
)

data class PortfolioResponse(
    val user_id: Long,
    val username: String,
    val balance: Double,
    val positions: List<PositionPayload>
)

data class LeaderboardPayload(
    val user_id: Long,
    val username: String,
    val balance: Double,
    val portfolio_value: Double,
    val total_equity: Double,
    val realized_pnl: Double,
    val unrealized_pnl: Double
)

interface ApiService {

    @POST("register")
    suspend fun register(
        @Body request: AuthRequest
    ): Response<Map<String, Any>>

    @POST("login")
    suspend fun login(
        @Body request: AuthRequest
    ): Response<AuthResponse>

    @POST("orders")
    suspend fun placeOrder(
        @Header("Authorization") authHeader: String,
        @Body request: OrderRequest
    ): Response<OrderPayload>

    @DELETE("orders/{symbol}/{id}")
    suspend fun cancelOrder(
        @Header("Authorization") authHeader: String,
        @Path("symbol") symbol: String,
        @Path("id") id: String
    ): Response<Map<String, Any>>

    @GET("portfolio")
    suspend fun getPortfolio(
        @Header("Authorization") authHeader: String
    ): Response<PortfolioResponse>

    @GET("orders/open")
    suspend fun getOpenOrders(
        @Header("Authorization") authHeader: String
    ): Response<List<OrderPayload>>

    @GET("leaderboard")
    suspend fun getLeaderboard(): Response<List<LeaderboardPayload>>
}
