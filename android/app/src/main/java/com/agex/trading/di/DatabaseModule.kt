package com.agex.trading.di

import android.content.Context
import androidx.room.Room
import com.agex.trading.data.local.TradingDao
import com.agex.trading.data.local.TradingDatabase
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.android.qualifiers.ApplicationContext
import dagger.hilt.components.SingletonComponent
import javax.inject.Singleton

@Module
@InstallIn(SingletonComponent::class)
object DatabaseModule {

    @Provides
    @Singleton
    fun provideDatabase(
        @ApplicationContext context: Context
    ): TradingDatabase {
        return Room.databaseBuilder(
            context,
            TradingDatabase::class.java,
            "agex_trading_db"
        ).fallbackToDestructiveMigration().build()
    }

    @Provides
    @Singleton
    fun provideDao(db: TradingDatabase): TradingDao {
        return db.dao
    }
}
