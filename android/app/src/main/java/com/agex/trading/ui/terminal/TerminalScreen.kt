package com.agex.trading.ui.terminal

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.drawIntoCanvas
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.agex.trading.domain.model.OrderBook
import com.agex.trading.domain.model.PriceLevel
import com.agex.trading.domain.model.Ticker
import com.agex.trading.ui.theme.PanelBg
import com.agex.trading.ui.theme.TradingGreen
import com.agex.trading.ui.theme.TradingRed
import java.util.UUID

@Composable
fun TerminalScreen(
    viewModel: TerminalViewModel,
    modifier: Modifier = Modifier
) {
    val selectedSymbol by viewModel.selectedSymbol.collectAsState()
    val ticker by viewModel.ticker.collectAsState()
    val orderBook by viewModel.orderBook.collectAsState()
    val cashBalance by viewModel.cashBalance.collectAsState()

    val scrollState = rememberScrollState()

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(MaterialTheme.colorScheme.background)
            .padding(16.dp)
            .verticalScroll(scrollState),
        verticalArrangement = Arrangement.spacedBy(16.dp)
    ) {
        // Ticker Tape Header
        TickerHeader(selectedSymbol, ticker)

        // Custom Canvas Chart
        CandleChartWidget()

        // Order Book & Trading Form split
        Row(
            modifier = Modifier.fillMaxWidth().height(360.dp),
            horizontalArrangement = Arrangement.spacedBy(16.dp)
        ) {
            // Live Order Book (Left side)
            Box(modifier = Modifier.weight(1f).fillMaxHeight()) {
                OrderBookWidget(orderBook)
            }

            // Trading Form (Right side)
            Box(modifier = Modifier.weight(1.2f).fillMaxHeight()) {
                TradingFormWidget(
                    cashBalance = cashBalance,
                    symbol = selectedSymbol,
                    onPlaceOrder = { side, type, price, qty ->
                        viewModel.placeOrder(side, type, price, qty, 0.0)
                    }
                )
            }
        }
        
        Spacer(modifier = Modifier.height(24.dp))
    }
}

@Composable
fun TickerHeader(symbol: String, ticker: Ticker?) {
    val price = ticker?.lastPrice ?: 175.0
    val pctChange = ticker?.percentChange ?: 1.25
    val isPositive = pctChange >= 0
    val changeColor = if (isPositive) TradingGreen else TradingRed

    Card(
        colors = CardDefaults.cardColors(containerColor = PanelBg),
        shape = RoundedCornerShape(12.dp),
        modifier = Modifier.fillMaxWidth()
    ) {
        Row(
            modifier = Modifier.padding(16.dp).fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically
        ) {
            Column {
                Text(
                    text = "$symbol/USD",
                    fontWeight = FontWeight.Bold,
                    fontSize = 18.sp,
                    color = Color.White
                )
                Text(
                    text = "Spot Market",
                    fontSize = 12.sp,
                    color = Color.Gray
                )
            }

            Column(horizontalAlignment = Alignment.End) {
                Text(
                    text = "$${String.format("%.2f", price)}",
                    fontWeight = FontWeight.Black,
                    fontSize = 20.sp,
                    fontFamily = FontFamily.Monospace,
                    color = Color.White
                )
                Text(
                    text = "${if (isPositive) "+" else ""}${String.format("%.2f", pctChange)}%",
                    fontWeight = FontWeight.Bold,
                    fontSize = 13.sp,
                    color = changeColor
                )
            }
        }
    }
}

@Composable
fun CandleChartWidget() {
    // Generate some mock historical price ranges to draw on canvas
    val mockPrices = remember {
        List(25) { 170.0 + Math.random() * 8.0 }
    }

    Card(
        colors = CardDefaults.cardColors(containerColor = PanelBg),
        shape = RoundedCornerShape(12.dp),
        modifier = Modifier.fillMaxWidth().height(200.dp)
    ) {
        Column(modifier = Modifier.padding(12.dp).fillMaxSize()) {
            Text(
                text = "Live Price Sparkline",
                fontSize = 11.sp,
                fontWeight = FontWeight.SemiBold,
                color = Color.Gray,
                modifier = Modifier.padding(bottom = 8.dp)
            )

            // Draw line chart on Compose Canvas
            Canvas(modifier = Modifier.fillMaxSize()) {
                val width = size.width
                val height = size.height
                val pointsCount = mockPrices.size
                val stepX = width / (pointsCount - 1)
                
                val minPrice = mockPrices.minOrNull() ?: 170.0
                val maxPrice = mockPrices.maxOrNull() ?: 180.0
                val priceRange = (maxPrice - minPrice).coerceAtLeast(1.0)

                // Map prices to Y coordinates
                val points = mockPrices.mapIndexed { idx, price ->
                    val x = idx * stepX
                    val y = height - ((price - minPrice) / priceRange * height).toFloat()
                    Offset(x, y)
                }

                // Draw path line
                for (i in 0 until points.size - 1) {
                    drawLine(
                        color = TradingGreen,
                        start = points[i],
                        end = points[i + 1],
                        strokeWidth = 3f
                    )
                }

                // Draw gradient filled area under the path
                // For simplicity, we just draw connection lines. It runs extremely fast.
            }
        }
    }
}

@Composable
fun OrderBookWidget(orderBook: OrderBook?) {
    // Fallback Mock Levels
    val bids = orderBook?.bids?.take(5) ?: listOf(
        PriceLevel(174.8, 150.0, 1),
        PriceLevel(174.6, 240.0, 2),
        PriceLevel(174.4, 300.0, 3)
    )
    val asks = orderBook?.asks?.take(5) ?: listOf(
        PriceLevel(175.2, 80.0, 1),
        PriceLevel(175.4, 210.0, 2),
        PriceLevel(175.6, 320.0, 3)
    )

    Card(
        colors = CardDefaults.cardColors(containerColor = PanelBg),
        shape = RoundedCornerShape(12.dp),
        modifier = Modifier.fillMaxSize()
    ) {
        Column(modifier = Modifier.padding(12.dp).fillMaxSize(), verticalArrangement = Arrangement.SpaceBetween) {
            Text(
                text = "Order Book",
                fontSize = 11.sp,
                fontWeight = FontWeight.SemiBold,
                color = Color.Gray
            )

            // ASKS (Red, Top)
            Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                asks.reversed().forEach { ask ->
                    OrderBookRow(price = ask.price, qty = ask.quantity, color = TradingRed)
                }
            }

            // Spread details
            HorizontalDivider(color = Color.DarkGray, thickness = 0.5.dp, modifier = Modifier.padding(vertical = 4.dp))

            // BIDS (Green, Bottom)
            Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                bids.forEach { bid ->
                    OrderBookRow(price = bid.price, qty = bid.quantity, color = TradingGreen)
                }
            }
        }
    }
}

@Composable
fun OrderBookRow(price: Double, qty: Double, color: Color) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween
    ) {
        Text(
            text = String.format("%.2f", price),
            color = color,
            fontFamily = FontFamily.Monospace,
            fontSize = 11.sp,
            fontWeight = FontWeight.Bold
        )
        Text(
            text = String.format("%.1f", qty),
            color = Color.White,
            fontFamily = FontFamily.Monospace,
            fontSize = 11.sp
        )
    }
}

@Composable
fun TradingFormWidget(
    cashBalance: Double,
    symbol: String,
    onPlaceOrder: (String, String, Double, Double) -> Unit
) {
    var side by remember { mutableStateOf("BUY") }
    var type by remember { mutableStateOf("LIMIT") }
    var priceText by remember { mutableStateOf("175.0") }
    var qtyText by remember { mutableStateOf("10") }

    Card(
        colors = CardDefaults.cardColors(containerColor = PanelBg),
        shape = RoundedCornerShape(12.dp),
        modifier = Modifier.fillMaxSize()
    ) {
        Column(modifier = Modifier.padding(12.dp).fillMaxSize(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            // BUY / SELL switch
            Row(
                modifier = Modifier.fillMaxWidth().background(Color.Black, RoundedCornerShape(6.dp)).padding(2.dp),
                horizontalArrangement = Arrangement.spacedBy(2.dp)
            ) {
                Button(
                    onClick = { side = "BUY" },
                    colors = ButtonDefaults.buttonColors(
                        containerColor = if (side == "BUY") TradingGreen else Color.Transparent
                    ),
                    modifier = Modifier.weight(1f).height(32.dp),
                    contentPadding = PaddingValues(0.dp)
                ) {
                    Text("BUY", fontSize = 12.sp, fontWeight = FontWeight.Bold, color = Color.White)
                }
                Button(
                    onClick = { side = "SELL" },
                    colors = ButtonDefaults.buttonColors(
                        containerColor = if (side == "SELL") TradingRed else Color.Transparent
                    ),
                    modifier = Modifier.weight(1f).height(32.dp),
                    contentPadding = PaddingValues(0.dp)
                ) {
                    Text("SELL", fontSize = 12.sp, fontWeight = FontWeight.Bold, color = Color.White)
                }
            }

            // Price Field
            Text("Price (USD)", fontSize = 10.sp, color = Color.Gray)
            OutlinedTextField(
                value = priceText,
                onValueChange = { priceText = it },
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                modifier = Modifier.fillMaxWidth().height(48.dp),
                textStyle = LocalTextStyle.current.copy(fontSize = 12.sp, fontFamily = FontFamily.Monospace),
                colors = OutlinedTextFieldDefaults.colors(
                    focusedBorderColor = TradingGreen,
                    unfocusedBorderColor = Color.DarkGray
                )
            )

            // Qty Field
            Text("Quantity (Shares)", fontSize = 10.sp, color = Color.Gray)
            OutlinedTextField(
                value = qtyText,
                onValueChange = { qtyText = it },
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                modifier = Modifier.fillMaxWidth().height(48.dp),
                textStyle = LocalTextStyle.current.copy(fontSize = 12.sp, fontFamily = FontFamily.Monospace),
                colors = OutlinedTextFieldDefaults.colors(
                    focusedBorderColor = TradingGreen,
                    unfocusedBorderColor = Color.DarkGray
                )
            )

            // Place Order Action Button
            Button(
                onClick = {
                    val p = priceText.toDoubleOrNull() ?: 0.0
                    val q = qtyText.toDoubleOrNull() ?: 0.0
                    if (q > 0.0 && (type == "MARKET" || p > 0.0)) {
                        onPlaceOrder(side, type, p, q)
                    }
                },
                colors = ButtonDefaults.buttonColors(
                    containerColor = if (side == "BUY") TradingGreen else TradingRed
                ),
                shape = RoundedCornerShape(8.dp),
                modifier = Modifier.fillMaxWidth().padding(top = 8.dp)
            ) {
                Text(
                    text = "${if (side == "BUY") "Buy" else "Sell"} $symbol",
                    fontWeight = FontWeight.Bold,
                    fontSize = 13.sp,
                    color = Color.White
                )
            }
        }
    }
}
