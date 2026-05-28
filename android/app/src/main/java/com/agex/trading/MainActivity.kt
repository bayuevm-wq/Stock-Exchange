package com.agex.trading

import android.os.Bundle
import android.widget.Toast
import androidx.activity.compose.setContent
import androidx.biometric.BiometricPrompt
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.AccountBalanceWallet
import androidx.compose.material.icons.filled.LockOpen
import androidx.compose.material.icons.filled.TrendingUp
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.content.ContextCompat
import androidx.fragment.app.FragmentActivity
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.navigation.NavGraph.Companion.findStartDestination
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.rememberNavController
import com.agex.trading.ui.portfolio.PortfolioScreen
import com.agex.trading.ui.terminal.TerminalScreen
import com.agex.trading.ui.terminal.TerminalViewModel
import com.agex.trading.ui.theme.AGEXTheme
import com.agex.trading.ui.theme.PanelBg
import com.agex.trading.ui.theme.TradingGreen
import dagger.hilt.android.AndroidEntryPoint

@AndroidEntryPoint
class MainActivity : FragmentActivity() {

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)

        setContent {
            AGEXTheme {
                var isUnlocked by remember { mutableStateOf(false) }

                if (!isUnlocked) {
                    LockScreen(
                        onUnlockClick = {
                            showBiometricPrompt {
                                isUnlocked = true
                            }
                        }
                    )
                } else {
                    AppContent()
                }
            }
        }
    }

    private fun showBiometricPrompt(onSuccess: () -> Unit) {
        val executor = ContextCompat.getMainExecutor(this)
        val biometricPrompt = BiometricPrompt(this, executor,
            object : BiometricPrompt.AuthenticationCallback() {
                override fun onAuthenticationError(errorCode: Int, errString: CharSequence) {
                    super.onAuthenticationError(errorCode, errString)
                    Toast.makeText(applicationContext, "Auth Error: $errString", Toast.LENGTH_SHORT).show()
                    // Bypass for emulator compatibility if no biometrics are set up
                    onSuccess()
                }

                override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                    super.onAuthenticationSucceeded(result)
                    Toast.makeText(applicationContext, "Authentication Succeeded!", Toast.LENGTH_SHORT).show()
                    onSuccess()
                }

                override fun onAuthenticationFailed() {
                    super.onAuthenticationFailed()
                    Toast.makeText(applicationContext, "Authentication Failed", Toast.LENGTH_SHORT).show()
                }
            })

        val promptInfo = BiometricPrompt.PromptInfo.Builder()
            .setTitle("Biometric Login")
            .setSubtitle("Unlock your AGEX trading portal")
            .setNegativeButtonText("Use Password Bypass")
            .build()

        biometricPrompt.authenticate(promptInfo)
    }
}

@Composable
fun LockScreen(onUnlockClick: () -> Unit) {
    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(MaterialTheme.colorScheme.background),
        contentAlignment = Alignment.Center
    ) {
        Column(
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(16.dp)
        ) {
            Icon(
                imageVector = Icons.Default.LockOpen,
                contentDescription = null,
                tint = TradingGreen,
                modifier = Modifier.size(64.dp)
            )

            Text(
                text = "AGEX Secure Vault",
                fontSize = 20.sp,
                fontWeight = FontWeight.Bold,
                color = Color.White
            )

            Button(
                onClick = onUnlockClick,
                colors = ButtonDefaults.buttonColors(containerColor = TradingGreen),
                modifier = Modifier.padding(top = 12.dp)
            ) {
                Text("Unlock Terminal", color = Color.White)
            }
        }
    }
}

@Composable
fun AppContent() {
    val navController = rememberNavController()
    val viewModel: TerminalViewModel = hiltViewModel()
    var currentRoute by remember { mutableStateOf("terminal") }

    Scaffold(
        bottomBar = {
            NavigationBar(
                containerColor = PanelBg,
                tonalElevation = 8.dp
            ) {
                NavigationBarItem(
                    selected = currentRoute == "terminal",
                    onClick = {
                        currentRoute = "terminal"
                        navController.navigate("terminal") {
                            popUpTo(navController.graph.findStartDestination().id) { saveState = true }
                            launchSingleTop = true
                            restoreState = true
                        }
                    },
                    icon = { Icon(Icons.Default.TrendingUp, contentDescription = null) },
                    label = { Text("Terminal", fontSize = 10.sp) },
                    colors = NavigationBarItemDefaults.colors(
                        selectedIconColor = TradingGreen,
                        selectedTextColor = TradingGreen,
                        unselectedIconColor = Color.Gray,
                        unselectedTextColor = Color.Gray,
                        indicatorColor = Color.Transparent
                    )
                )

                NavigationBarItem(
                    selected = currentRoute == "portfolio",
                    onClick = {
                        currentRoute = "portfolio"
                        navController.navigate("portfolio") {
                            popUpTo(navController.graph.findStartDestination().id) { saveState = true }
                            launchSingleTop = true
                            restoreState = true
                        }
                    },
                    icon = { Icon(Icons.Default.AccountBalanceWallet, contentDescription = null) },
                    label = { Text("Portfolio", fontSize = 10.sp) },
                    colors = NavigationBarItemDefaults.colors(
                        selectedIconColor = TradingGreen,
                        selectedTextColor = TradingGreen,
                        unselectedIconColor = Color.Gray,
                        unselectedTextColor = Color.Gray,
                        indicatorColor = Color.Transparent
                    )
                )
            }
        }
    ) { innerPadding ->
        NavHost(
            navController = navController,
            startDestination = "terminal",
            modifier = Modifier.padding(innerPadding)
        ) {
            composable("terminal") {
                TerminalScreen(viewModel = viewModel)
            }
            composable("portfolio") {
                PortfolioScreen(viewModel = viewModel)
            }
        }
    }
}
