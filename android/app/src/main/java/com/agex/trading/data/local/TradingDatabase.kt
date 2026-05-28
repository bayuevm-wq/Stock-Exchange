package com.agex.trading.data.local

import androidx.room.Dao
import androidx.room.Database
import androidx.room.Entity
import androidx.room.Insert
import androidx.room.OnConflictStrategy
import androidx.room.PrimaryKey
import androidx.room.Query
import androidx.room.RoomDatabase
import kotlinx.coroutines.flow.Flow

// Room database entities
@Entity(tableName = "watchlist")
data class WatchlistEntity(
    @PrimaryKey val symbol: String,
    val isFavorite: Boolean = true
)

@Entity(tableName = "positions")
data class PositionEntity(
    @PrimaryKey val symbol: String,
    val quantity: Double,
    val averageEntryPrice: Double,
    val realizedPnL: Double,
    val unrealizedPnL: Double
)

@Entity(tableName = "portfolio")
data class PortfolioEntity(
    @PrimaryKey val id: Int = 1,
    val balance: Double,
    val totalEquity: Double
)

@Dao
interface TradingDao {
    @Query("SELECT * FROM watchlist")
    fun getWatchlistFlow(): Flow<List<WatchlistEntity>>

    @Insert(onConflict = OnConflictStrategy.REPLACE)
    suspend fun insertWatchlist(item: WatchlistEntity)

    @Query("DELETE FROM watchlist WHERE symbol = :symbol")
    suspend fun deleteWatchlist(symbol: String)

    @Query("SELECT * FROM positions")
    fun getPositionsFlow(): Flow<List<PositionEntity>>

    @Insert(onConflict = OnConflictStrategy.REPLACE)
    suspend fun insertPositions(positions: List<PositionEntity>)

    @Query("DELETE FROM positions")
    suspend fun clearPositions()

    @Query("SELECT * FROM portfolio WHERE id = 1")
    fun getPortfolioFlow(): Flow<PortfolioEntity?>

    @Insert(onConflict = OnConflictStrategy.REPLACE)
    suspend fun insertPortfolio(portfolio: PortfolioEntity)
}

@Database(entities = [WatchlistEntity::class, PositionEntity::class, PortfolioEntity::class], version = 1, exportSchema = false)
abstract class TradingDatabase : RoomDatabase() {
    abstract val dao: TradingDao
}
