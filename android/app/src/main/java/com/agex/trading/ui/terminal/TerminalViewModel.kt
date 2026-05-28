package com.agex.trading.ui.terminal

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.agex.trading.domain.model.OrderBook
import com.agex.trading.domain.model.Position
import com.agex.trading.domain.model.Ticker
import com.agex.trading.domain.model.Trade
import com.agex.trading.domain.repository.TradingRepository
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import javax.inject.Inject

@HiltViewModel
class TerminalViewModel @Inject constructor(
    private val repository: TradingRepository
) : ViewModel() {

    private val _selectedSymbol = MutableStateFlow("AAPL")
    val selectedSymbol: StateFlow<String> = _selectedSymbol

    // Expose WebSocket connection status
    val wsConnected: StateFlow<Boolean> = repository.observeWebSocketStatus()
        .stateIn(viewModelScope, SharingStarted.WhileSubscribed(5000), false)

    // FlatMapLatest automatically switches flow emission when selectedSymbol changes
    val ticker: StateFlow<Ticker?> = _selectedSymbol.flatMapLatest { sym ->
        repository.getTickerFlow(sym)
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5000), null)

    val orderBook: StateFlow<OrderBook?> = _selectedSymbol.flatMapLatest { sym ->
        repository.getOrderBookFlow(sym)
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5000), null)

    val recentTrades: StateFlow<List<Trade>> = _selectedSymbol.flatMapLatest { sym ->
        repository.getRecentTradesFlow(sym)
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5000), emptyList())

    // Portfolio balance and positions state
    private val _cashBalance = MutableStateFlow(10000.0)
    val cashBalance: StateFlow<Double> = _cashBalance

    private val _positions = MutableStateFlow<List<Position>>(emptyList())
    val positions: StateFlow<List<Position>> = _positions

    init {
        repository.connectWebSocket(null) // Connect websocket
        fetchPortfolio()
    }

    fun selectSymbol(symbol: String) {
        _selectedSymbol.value = symbol
    }

    fun fetchPortfolio() {
        viewModelScope.launch {
            repository.getPortfolio().onSuccess { (cash, posList) ->
                _cashBalance.value = cash
                _positions.value = posList
            }
        }
    }

    fun placeOrder(side: String, type: String, price: Double, quantity: Double, stopPrice: Double) {
        viewModelScope.launch {
            repository.placeOrder(
                symbol = _selectedSymbol.value,
                side = side,
                type = type,
                price = price,
                quantity = quantity,
                stopPrice = stopPrice
            ).onSuccess {
                fetchPortfolio() // refresh positions list
            }
        }
    }

    override fun onCleared() {
        super.onCleared()
        repository.disconnectWebSocket()
    }
}
