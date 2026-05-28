package com.agex.trading.di

import com.agex.trading.data.repository.TradingRepositoryImpl
import com.agex.trading.domain.repository.TradingRepository
import dagger.Binds
import dagger.Module
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent
import javax.inject.Singleton

@Module
@InstallIn(SingletonComponent::class)
abstract class RepositoryModule {

    @Binds
    @Singleton
    abstract fun bindRepository(
        impl: TradingRepositoryImpl
    ): TradingRepository
}
